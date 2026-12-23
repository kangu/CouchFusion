//go:build linux || darwin

package managed

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

type siteEvent struct {
	Seq     uint64
	kind    string
	at      time.Time
	payload json.RawMessage
}

// Subscribers keep a cursor and a wake-up channel. A slow client never blocks
// a producer or allocates an unbounded queue of old job snapshots.
type siteFeed struct {
	mu      sync.Mutex
	seq     uint64
	events  []siteEvent
	bytes   int
	changed chan struct{}
}

func newFeed() *siteFeed {
	return &siteFeed{seq: uint64(time.Now().UnixMicro()), changed: make(chan struct{})}
}

func (s *server) feed(site string) *siteFeed { return s.feeds[site] }

func (f *siteFeed) publish(kind string, value any) {
	if f == nil {
		return
	} // a non-site repository has no site stream
	raw, err := json.Marshal(value)
	if err != nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	f.events = append(f.events, siteEvent{Seq: f.seq, kind: kind, at: time.Now().UTC(), payload: raw})
	f.bytes += len(raw)
	for len(f.events) > 300 || (len(f.events) > 1 && f.bytes > 4<<20) {
		f.bytes -= len(f.events[0].payload)
		f.events[0] = siteEvent{}
		f.events = f.events[1:]
	}
	close(f.changed)
	f.changed = make(chan struct{})
}

func (f *siteFeed) after(cursor uint64) ([]siteEvent, <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cursor > f.seq {
		cursor = 0
	}
	i := len(f.events)
	for i > 0 && f.events[i-1].Seq > cursor {
		i--
	}
	return append([]siteEvent(nil), f.events[i:]...), f.changed
}

func (e siteEvent) view(slotOrigin string) map[string]any {
	payload := map[string]any{"seq": e.Seq, "type": e.kind, "time": e.at}
	switch e.kind {
	case "dev.status":
		var dev map[string]any
		if json.Unmarshal(e.payload, &dev) == nil && dev != nil {
			dev["url"] = slotOrigin
			payload["dev"] = dev
		}
	case "registry.changed":
		payload["registry"] = e.payload
	default:
		payload[e.kind] = e.payload
	}
	return payload
}

func (s *server) siteEvents(w http.ResponseWriter, r *http.Request, site *config.Site) {
	cursor, err := controlapi.Cursor(r)
	if err != nil {
		cursor = 0
	}
	stream := controlapi.StartStream(w, "site")
	if stream == nil {
		return
	}
	origin := identity(r).origin(site.SlotPort)
	feed := s.feed(site.ID)
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		events, changed := feed.after(cursor)
		for _, e := range events {
			if !stream.Send(e.Seq, e.view(origin)) {
				return
			}
			cursor = e.Seq
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		case <-heartbeat.C:
			if !stream.KeepAlive() {
				return
			}
		case <-changed:
		}
	}
}
