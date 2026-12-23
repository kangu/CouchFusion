//go:build linux || darwin

package managed

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

func waitJob(t *testing.T, s *server, id string) jobs.Snapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, err := s.store.Job(t.Context(), id)
		if err != nil || j == nil {
			t.Fatalf("missing job %s: %v", id, err)
		}
		if j.Status != jobs.Running && j.Status != jobs.Queued {
			return *j
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("job did not terminate: %s", id)
	return jobs.Snapshot{}
}

func post(s *server, path, body string) *httptest.ResponseRecorder {
	return perform(s.control(true), tailRequest("POST", path, body))
}

func TestQueueRetryLeaseCancellationAndResumption(t *testing.T) {
	s := testServer(t)
	var runs atomic.Int32
	entered := make(chan struct{})
	work := func(task *task) (any, *controlapi.Error) {
		if runs.Add(1) == 1 {
			close(entered)
		}
		task.info("start", "token=private")
		<-task.ctx.Done()
		return nil, problem("process", "request cancelled")
	}
	initial, err := s.submit("blog", "example", "retry", work)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	var group sync.WaitGroup
	for range 10 {
		group.Add(1)
		go func() {
			defer group.Done()
			replay, err := s.submit("blog", "example", "retry", work)
			if err != nil || replay.ID != initial.ID {
				t.Error("retry did not return current job")
			}
		}()
	}
	group.Wait()
	if runs.Load() != 1 {
		t.Fatal("operation started more than once")
	}
	if _, err := s.submit("blog", "other", "", work); err == nil || err.Code != "conflict" || err.Fields["activeJobId"] != initial.ID {
		t.Fatal("did not share site lease")
	}
	if _, err := s.submit("blog", "other", "retry", work); err == nil || err.Code != "conflict" {
		t.Fatal("key crossed job types")
	}
	path := api + "/jobs/" + initial.ID
	checkError(t, post(s, path+"/cancel", `{"extra":true}`), 400, "invalid_request")
	checkError(t, post(s, path+"/cancel", `{}{}`), 400, "invalid_request")
	checkError(t, post(s, path+"/cancel", strings.Repeat("x", 1024*1024+1)), 413, "request_too_large")
	checkError(t, post(s, api+"/jobs/missing/cancel", "{}"), 404, "not_found")
	delivered := make(chan string, 1)
	go func() { delivered <- get(s, path+"/events").Body.String() }()
	if w := post(s, path+"/cancel", "{}"); w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	j := waitJob(t, s, initial.ID)
	if j.Status != jobs.Cancelled || j.Error == nil || strings.Contains(j.Events[0].Text, "private") {
		t.Fatalf("bad cancellation %+v", j)
	}
	select {
	case text := <-delivered:
		if strings.Count(text, "event: job") != 2 || !strings.Contains(text, "job.failed") || strings.Contains(text, "private") {
			t.Fatal("stream lost events or leaked private data")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream remained open")
	}
	success, err := s.submit("blog", "next", "", func(task *task) (any, *controlapi.Error) {
		task.info("finish", "done")
		return map[string]int{"files": 1}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	completed := waitJob(t, s, success.ID)
	if completed.Status != jobs.Succeeded || string(completed.Result) != `{"files":1}` {
		t.Fatalf("lost result %s", completed.Result)
	}
}

func TestSiteEventsBoundedReplayAndOrigin(t *testing.T) {
	s := testServer(t)
	feed := s.feed("blog")
	for i := range 310 {
		feed.publish("log", jobs.Event{ID: uint64(i + 1), Text: fmt.Sprint(i)})
	}
	feed.publish("dev.status", map[string]string{"url": "http://old", "status": "ready"})
	events, changed := feed.after(0)
	if len(events) != 300 {
		t.Fatalf("replayed %d events", len(events))
	}
	cursor := events[len(events)-2].Seq
	replay, _ := feed.after(cursor)
	if len(replay) != 1 || replay[0].Seq <= cursor {
		t.Fatal("cursor ignored")
	}
	if older, _ := feed.after(cursor + 999); len(older) != 300 {
		t.Fatal("invalid cursor did not reset")
	}
	feed.publish("registry.changed", map[string]any{"added": []string{"hero"}, "removed": []string{}})
	select {
	case <-changed:
	default:
		t.Fatal("subscriber not notified")
	}
	req := tailRequest("GET", fmt.Sprintf("%s/events?after=%d", sitePath, cursor), "")
	ctx, cancel := context.WithCancel(req.Context())
	w := &cancelWriter{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
	s.control(true).ServeHTTP(w, req.WithContext(ctx))
	if text := w.Body.String(); strings.Contains(text, "http://old") || !strings.Contains(text, "https://demo.example.test:9181") || !strings.Contains(text, `"registry":{"added"`) || strings.Count(text, "event: site") != 2 {
		t.Fatalf("bad event replay: %.500s", text)
	}
}

type cancelWriter struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w *cancelWriter) Flush() {
	w.ResponseRecorder.Flush()
	if strings.Contains(w.Body.String(), "registry.changed") {
		w.cancel()
	}
}

func TestWorkerFailureAndPanicAreTerminalAndRedacted(t *testing.T) {
	s := testServer(t)
	for _, crash := range []bool{false, true} {
		j, err := s.submit("blog", "test", "", func(task *task) (any, *controlapi.Error) {
			if crash {
				panic("private")
			}
			return nil, &controlapi.Error{Code: "validation", Message: "token=private", Fields: map[string]any{"count": 3}}
		})
		if err != nil {
			t.Fatal(err)
		}
		result := waitJob(t, s, j.ID)
		raw, _ := json.Marshal(result)
		if result.Status != jobs.Failed || result.Error == nil || strings.Contains(string(raw), "private") || (!crash && !strings.Contains(string(raw), `"count":3`)) {
			t.Fatal("worker failure unsafe or missing fields")
		}
	}
}

func TestBodyRequiresOneBoundedJSONObject(t *testing.T) {
	for body, want := range map[string]int{"": 200, "{}": 200, "null": 400, "[]": 400, " { } 42": 400, `{"x":1}`: 400, strings.Repeat(" ", 20): 413} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		if readBody(w, r, &struct{}{}, 10) != (want == 200) || w.Code != want {
			t.Errorf("%q: %v", body, w)
		}
	}
}

func TestBoundedBodyWithoutDeclaredLength(t *testing.T) {
	for body, want := range map[string]int{
		"\n  ": 200, "null": 400, `{"n":1}`: 200, `{"n":1,"k":1}`: 400,
		`{"n":2} {}`: 400, `{"n":123456789}`: 413, `{"n":2}        `: 413,
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		r.ContentLength = -1
		var dst struct {
			N int `json:"n"`
		}
		if readBody(w, r, &dst, 14) != (want == 200) || w.Code != want {
			t.Errorf("%q: %v", body, w)
		}
		if want == 200 && body[0] == '{' && dst.N != 1 {
			t.Error("valid fields were not decoded into the supplied value")
		}
	}
}
