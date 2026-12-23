//go:build linux || darwin

package managed

import (
	"bufio"
	"context"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

func (s *server) monitorDev() {
	for _, d := range s.dev {
		d.reconcile(true)
		s.background(func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-s.ctx.Done():
					return
				case <-ticker.C:
					d.reconcile(false)
				}
			}
		})
		s.background(func() { d.flushLogs(s.ctx) })
		if s.cfg.Server.Runner == "systemd" {
			s.background(d.followJournal)
		}
	}
}

func (d *devSession) reconcile(initial bool) {
	d.op.Lock()
	defer d.op.Unlock()
	s := d.server
	row := d.current()
	if initial {
		saved, err := s.store.Dev(s.ctx, d.site.ID)
		if err != nil {
			return
		}
		row = saved
	}
	unit, err := s.units.state(s.ctx, d.site.DevUnit)
	if err != nil {
		return
	}
	if unit.running() {
		if initial || row.Status == "stopped" {
			d.invalidate()
			row.Status = "starting"
			if d.update(row, "", unit.memory) == nil {
				d.waitReady(row.Token)
			}
		} else if memoryBucket(d.memory) != memoryBucket(unit.memory) {
			_ = d.update(row, d.problem, unit.memory)
		}
		return
	}
	if initial || row.Status == "ready" || row.Status == "starting" {
		d.invalidate()
		row.Status = "stopped"
		message := ""
		if !initial && unit.result != "success" {
			row.Status = "failed"
			message = "The dev service stopped unexpectedly."
		}
		_ = d.update(row, message, nil)
	}
}

func memoryBucket(b *uint64) int64 {
	if b == nil {
		return -1
	}
	return int64(*b / (16 << 20))
}

func (s *server) devLog(unit, stream, text string) {
	site := strings.TrimSuffix(strings.TrimPrefix(unit, "cf-dev@"), ".service")
	d := s.dev[site]
	if d == nil || d.site.DevUnit != unit {
		return
	}
	token := d.current().Token
	text = redact.WithValues([]string{token}).Text(text)
	if len(text) > 8192 {
		text = text[:8192] + "…"
	}
	select {
	case d.logs <- devLine{stream, text}:
	default:
	}
}

func (d *devSession) flushLogs(ctx context.Context) {
	var id uint64
	for {
		var first devLine
		select {
		case <-ctx.Done():
			return
		case first = <-d.logs:
		}
		batch := []string{first.text}
		stream := first.stream
		size := len(first.text)
		timer := time.NewTimer(250 * time.Millisecond)
	collect:
		for {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				break collect
			case line := <-d.logs:
				if line.stream == "stderr" {
					stream = "stderr"
				}
				if size < 64<<10 && len(batch) < 200 {
					batch = append(batch, line.text)
					size += len(line.text)
				}
			}
		}
		id++
		d.server.feed(d.site.ID).publish("log", jobs.Event{ID: id, Time: time.Now().UTC(), Code: "dev.log", Text: strings.Join(batch, "\n"), Stream: stream})
	}
}

func (d *devSession) followJournal() {
	s := d.server
	s.followJournal(s.ctx, d.site.DevUnit, "30", s.devLog)
}

func (s *server) followJournal(ctx context.Context, unit, count string, log func(string, string, string)) {
	cmd := limitedCommand(ctx, s.cfg.Toolchain.Journalctl, "-u", unit, "-o", "json", "-f", "-n", count, "--no-pager")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err = cmd.Start(); err != nil {
		out.Close()
		return
	}
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 16<<10), 512<<10)
	for scan.Scan() {
		if event, ok := journalEvent(scan.Bytes()); ok {
			log(unit, event.Stream, event.Text)
		}
	}
	_ = out.Close()
	_ = cmd.Wait()
}
