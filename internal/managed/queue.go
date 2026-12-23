//go:build linux || darwin

package managed

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/mutationlease"
)

// The local launcher keeps its jobs in memory. Managed work must be durable
// before it starts and must never be replayed automatically on restart.
type queue struct {
	mu      sync.Mutex
	leases  *mutationlease.Manager
	active  map[string]activeJob
	workers sync.WaitGroup
}

type activeJob struct {
	scope, kind string
	cancel      context.CancelFunc
	changed     chan struct{}
}

type task struct {
	s        *server
	ctx      context.Context
	snapshot jobs.Snapshot
	release  func()
	next     uint64
}

type work func(*task) (any, *controlapi.Error)

func newQueue() *queue {
	return &queue{leases: mutationlease.NewManager(), active: map[string]activeJob{}}
}

func randomID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *server) begin(site, kind, key string) (*task, *jobs.Snapshot, *controlapi.Error) {
	q := s.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil, nil, problem("unavailable", "Server is shutting down.")
	}
	if key != "" {
		prior, err := s.store.ByKey(s.ctx, key)
		if err != nil {
			return nil, nil, problem("internal", "Could not check the retry key.")
		}
		if prior != nil {
			if prior.Type != kind || prior.SiteID != site || !s.visible(prior) {
				return nil, nil, problem("conflict", "Retry key belongs to a different operation.")
			}
			return nil, prior, nil
		}
	}
	job := jobs.Snapshot{ID: randomID(), Type: kind, SiteID: site, WorkspaceID: s.cfg.Workspace.ID, CreatedAt: time.Now().UTC(), Status: jobs.Queued, Events: []jobs.Event{}}
	release, err := q.leases.Acquire(site, job.ID, kind)
	if err != nil {
		var busy mutationlease.ConflictError
		if errors.As(err, &busy) {
			return nil, nil, &controlapi.Error{Code: "conflict", Message: "Another job is already running for this site.", Fields: map[string]any{"activeJobId": busy.ActiveOwnerID}}
		}
		return nil, nil, problem("internal", "Could not acquire the job lease.")
	}
	prior, err := s.store.Enqueue(s.ctx, job, key)
	if err != nil || prior != nil {
		release()
		if err != nil {
			return nil, nil, problem("internal", "Could not save the new job.")
		}
		if prior.Type != kind || prior.SiteID != site || !s.visible(prior) {
			return nil, nil, problem("conflict", "Retry key belongs to a different operation.")
		}
		return nil, prior, nil
	}
	ctx, cancel := context.WithCancel(s.ctx)
	q.active[job.ID] = activeJob{scope: site, kind: kind, cancel: cancel, changed: make(chan struct{})}
	q.workers.Add(1)
	s.feed(site).publish("job", job)
	return &task{s: s, ctx: ctx, snapshot: job, release: release}, &job, nil
}

func (s *server) submit(site, kind, key string, fn work) (*jobs.Snapshot, *controlapi.Error) {
	t, j, err := s.begin(site, kind, key)
	if t != nil {
		go t.execute(fn)
	}
	return j, err
}

func (q *queue) current(site string) (string, string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for id, job := range q.active {
		if job.scope == site {
			return id, job.kind
		}
	}
	return "", ""
}

func (q *queue) wake(id string) <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.active[id].changed
}

func (q *queue) signal(id string, done bool) {
	job := q.active[id]
	close(job.changed)
	if done {
		job.cancel()
		delete(q.active, id)
	} else {
		job.changed = make(chan struct{})
		q.active[id] = job
	}
}

func (s *server) cancelJob(w http.ResponseWriter, r *http.Request) {
	if !readBody(w, r, &struct{}{}, maxBody) {
		return
	}
	j := s.lookupJob(w, r)
	if j == nil {
		return
	}
	s.queue.mu.Lock()
	active, ok := s.queue.active[j.ID]
	if ok {
		active.cancel()
	}
	s.queue.mu.Unlock()
	if !ok {
		fail(w, "not_found", "Job not found or no longer running.")
		return
	}
	controlapi.WriteData(w, 202, j)
}

// Only the worker touches its snapshot. Readers observe committed SQLite
// versions. Signal after a save so reconnecting streams can't miss an event.
func (t *task) persist(done bool) error {
	q := t.s.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	err := t.s.store.Save(context.WithoutCancel(t.ctx), t.snapshot)
	if err == nil {
		t.s.feed(t.snapshot.SiteID).publish("job", t.snapshot)
	} else {
		log.Printf("failed to persist job %s", t.snapshot.ID)
		q.active[t.snapshot.ID].cancel()
	}
	if done {
		t.release()
	}
	q.signal(t.snapshot.ID, done)
	return err
}

func (t *task) appendEvent(level, code, text string) {
	t.next++
	text = redact.Text(text)
	if len(text) > 8192 {
		text = text[:8192] + "…"
	}
	events := t.snapshot.Events
	if len(events) >= 200 {
		events = events[1:]
	}
	t.snapshot.Events = append(events, jobs.Event{ID: t.next, Time: time.Now().UTC(), Code: code, Level: level, Text: text})
}

func (t *task) event(level, code, text string) { t.appendEvent(level, code, text); t.persist(false) }
func (t *task) info(code, text string)         { t.event("info", code, text) }
func (t *task) warn(code, text string)         { t.event("warn", code, text) }
func (t *task) setResult(result any) {
	if b, err := json.Marshal(result); err == nil {
		t.snapshot.Result = b
		t.persist(false)
	}
}

func (t *task) execute(fn work) (failure *controlapi.Error) {
	defer t.s.queue.workers.Done()
	var result any
	defer func() {
		if recover() != nil {
			failure = problem("internal", "The job stopped unexpectedly.")
		}
		t.snapshot.CompletedAt = time.Now().UTC()
		if result != nil {
			b, err := json.Marshal(result)
			if err != nil {
				failure = problem("internal", "Could not encode the job result.")
			} else {
				t.snapshot.Result = b
			}
		}
		if failure != nil {
			t.snapshot.Status = jobs.Failed
			if t.ctx.Err() != nil {
				t.snapshot.Status = jobs.Cancelled
			}
			failure.Message = redact.Text(failure.Message)
			t.snapshot.Error = &jobs.SafeError{Code: failure.Code, Message: failure.Message}
			if len(failure.Fields) > 0 {
				t.snapshot.Error.Fields, _ = json.Marshal(failure.Fields)
			}
			t.appendEvent("error", "job.failed", failure.Message)
		} else {
			t.snapshot.Status = jobs.Succeeded
		}
		if err := t.persist(true); err != nil {
			failure = problem("internal", "Could not save the final job status.")
		}
	}()
	t.snapshot.StartedAt = time.Now().UTC()
	t.snapshot.Status = jobs.Running
	if err := t.persist(false); err != nil {
		return problem("internal", "Could not start the job.")
	}
	if t.ctx.Err() != nil {
		return problem("process", "Job cancelled.")
	}
	result, failure = fn(t)
	return failure
}
