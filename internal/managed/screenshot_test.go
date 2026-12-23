//go:build linux || darwin

package managed

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const imageFixture = "data:image/png;base64,iVBORw0KGgo="

func TestScreenshotFormatsAndLimits(t *testing.T) {
	for _, data := range []string{imageFixture, "data:image/jpeg;base64,/9j/", "data:image/webp;base64,UklGRgAAAABXRUJQ"} {
		if !validScreenshot(data) {
			t.Fatalf("invalid format %q", data)
		}
	}
	oversized := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 10<<20)...)
	for _, data := range []string{
		"", "https://example.test/a.jpg", "data:image/png;base64,invalid",
		"data:image/jpeg;base64,iVBORw0KGgo=", "data:image/png;base64,iVBORw0KGgp=",
		imageFixture + "AAAA", "data:image/png;base64,iVBORw0KGgoAA",
		"data:image/png;base64,iVBORw0KGgoA" + strings.Repeat("AAAA", 1024) + "AA!A",
		"data:image/png;base64," + base64.StdEncoding.EncodeToString(oversized[:maxImageBytes+1]),
	} {
		if validScreenshot(data) {
			t.Fatal("accepted invalid image")
		}
	}
}

func BenchmarkScreenshotValidation(b *testing.B) {
	raw := make([]byte, maxImageBytes)
	copy(raw, "\x89PNG\r\n\x1a\n")
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	b.ReportAllocs()
	b.SetBytes(maxImageBytes)
	b.ResetTimer()
	for range b.N {
		if !validScreenshot(data) {
			b.Fatal("maximum size screenshot was rejected")
		}
	}
}

func TestScreenshotRunnerEphemeralTurnAndFilteredEvents(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "apps/blog"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, "blog.json"), `{"jobId":"abc","screenshot":true,"kind":"request","prompt":"Review"}`)
	path := filepath.Join(dir, "abc.sock")
	ln, err := bindScreenshot(path, "process_group")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	sent := make(chan error, 1)
	go func() { sent <- ln.send(ctx, imageFixture) }()
	fake, err := filepath.Abs("../../server/tests/smoke/fake-codex.sh")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = RunAgent(ctx, "blog", dir, dir, fake, &out); err != nil {
		t.Fatal(err)
	}
	if err = <-sent; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "iVBOR") || strings.Contains(out.String(), "never relay") || !strings.Contains(out.String(), "Layout checked.") || !strings.Contains(out.String(), `"input_tokens":21`) || !strings.Contains(out.String(), "turn.completed") {
		t.Fatal("unexpected screenshot projection")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("socket left behind")
	}
}

func TestScreenshotOnlyDeliveredToExpectedPeer(t *testing.T) {
	dir := t.TempDir()
	ln, err := bindScreenshot(filepath.Join(dir, "auth.sock"), "process_group")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ln.uid++
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	sent := make(chan error, 1)
	go func() { sent <- ln.send(ctx, imageFixture) }()
	socket, cleanup, err := shortSocketDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	c, err := net.Dial("unix", filepath.Join(socket, "auth.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(time.Second))
	if n, err := c.Read(make([]byte, 1)); n > 0 || err == nil {
		t.Fatal("unexpected peer read the screenshot")
	}
	cancel()
	if err := <-sent; err == nil {
		t.Fatal("wrong UID was accepted")
	}
}

func TestScreenshotStaysOutOfSpecAndHistory(t *testing.T) {
	s := testServer(t)
	prepareSite(t, s)
	pageFixture(t, s, 200, "{}")
	dir := filepath.Join(s.cfg.Server.RunDir, "agent")
	fakeAgentUnit(t, s, `cd "`+dir+`"
python3 - <<'PY'
import json,socket
job=json.load(open("blog.json"))
assert job["screenshot"] is True and "iVBOR" not in str(job)
with socket.socket(socket.AF_UNIX) as sock:
    sock.connect(job["jobId"]+".sock")
    assert sock.makefile().read() == "data:image/png;base64,iVBORw0KGgo="
print('{"type":"turn.completed"}')
PY`)
	j := runRequest(t, s, "shot", `{"prompt":"review","screenshot":"`+imageFixture+`"}`)
	b, _ := json.Marshal(j)
	if j.Status != "succeeded" || strings.Contains(string(b), "iVBOR") || strings.Contains(get(s, requestsURL).Body.String(), "iVBOR") {
		t.Fatal("image persisted or delivery failed", j.Error)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("agent files retained", err)
	}
	r := tailRequest("POST", requestsURL, `{"prompt":"review","screenshot":"data:image/jpeg;base64,iVBORw0KGgo="}`)
	r.Header.Set("Idempotency-Key", "bad")
	checkError(t, perform(s.control(true), r), 422, "validation")
}
