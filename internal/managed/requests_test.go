//go:build linux || darwin

package managed

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

const requestsURL = sitePath + "/requests"

func TestPageContextOverBudgetRetainsSelectedPageAndOriginalIndex(t *testing.T) {
	raw := `{"pages":[{"path":"/","documents":[{"id":"one","rev":"a"}]},{"path":"/selected","documents":[{"id":"two","rev":"b","key":9007199254740993}]},{"path":"/other","documents":[{"id":"three","rev":"c"}]}]}`
	var docs pageDocuments
	if err := docs.decode(strings.NewReader(raw), "/selected", 50); err != nil {
		t.Fatal(err)
	}
	if !docs.truncated || docs.count != 3 || len(docs.pages) != 1 || docs.pages[0].index != 2 {
		t.Fatal("wrong context selection")
	}
	s := testServer(t)
	root := prepareSite(t, s)
	folder, err := newRequestFolder(s.appFiles("blog"))
	if err != nil {
		t.Fatal(err)
	}
	revs, err := folder.writeContext(json.RawMessage(`{"pages":[{"path":"/"},{"path":"/selected"}]}`), docs, "/selected")
	if err != nil || len(revs) != 1 || revs["two"] != "b" {
		t.Fatal("wrong document base", err)
	}
	data, err := folder.files.read("pages/002.json", 2048)
	if err != nil || !strings.Contains(string(data), "9007199254740993") {
		t.Fatal("numeric precision lost", err)
	}
	if _, err := newRequestFolder(s.appFiles("blog")); err == nil {
		t.Fatal("reused an active request folder")
	}
	if err = folder.close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(root, ".couchfusion/request")); !os.IsNotExist(err) {
		t.Fatal("request folder still present")
	}
}

func pageFixture(t *testing.T, s *server, applyCode int, applyAnswer string) *atomic.Int32 {
	t.Helper()
	var applies atomic.Int32
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Couchfusion-Control-Token") != "dev-fixture-key" {
			t.Error("wrong token")
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /__couchfusion/control/pages":
			io.WriteString(w, `{"pages":[{"path":"/","title":"Home"}],"defaultLocale":"en","locales":["en"]}`)
		case "GET /__couchfusion/control/page-documents?all=1":
			io.WriteString(w, `{"pages":[{"path":"/","documents":[{"id":"page-home","rev":"2-c","body":"old page body"}]}]}`)
		case "POST /__couchfusion/control/pages/check", "POST /__couchfusion/control/pages/apply":
			var b struct {
				Operations []struct{ Op, Body string }
				BaseRevs   map[string]string
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.Operations) != 1 || b.Operations[0].Op != "page.update" || b.Operations[0].Body != "new page body" || b.BaseRevs["page-home"] != "2-c" {
				t.Error("lost revision or operation")
				w.WriteHeader(422)
				return
			}
			if strings.HasSuffix(r.URL.Path, "check") {
				io.WriteString(w, `{"ok":true,"problems":[],"preview":[{"path":"/"}]}`)
			} else {
				applies.Add(1)
				w.WriteHeader(applyCode)
				io.WriteString(w, applyAnswer)
			}
		default:
			t.Errorf("unknown dev route %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(h.Close)
	d := s.dev["blog"]
	d.site.DevPort = h.Listener.Addr().(*net.TCPAddr).Port
	if err := d.update(state.DevSession{Status: "ready", Token: "dev-fixture-key"}, "", nil); err != nil {
		t.Fatal(err)
	}
	return &applies
}

const proposalScript = `grep -q 'pages/001.json' .couchfusion/request/context.json
grep -q 'old page body' .couchfusion/request/pages/001.json
echo '{"summary":"Changed home","operations":[{"op":"page.update","path":"/","body":"new page body"}]}' > .couchfusion/request/operations.json
echo '{"type":"turn.completed"}'`

func runRequest(t *testing.T, s *server, key, body string) jobs.Snapshot {
	t.Helper()
	r := tailRequest("POST", requestsURL, body)
	r.Header.Set("Idempotency-Key", key)
	res := perform(s.control(true), r)
	if res.Code != 202 {
		t.Fatalf("request %d %s", res.Code, res.Body)
	}
	return waitJob(t, s, dataOf[jobs.Snapshot](t, res).ID)
}

func TestPageRequestProposeReviewApplyAndFollowUp(t *testing.T) {
	s := testServer(t)
	root := prepareSite(t, s)
	checkError(t, get(s, sitePath+"/pages"), 409, "conflict")
	checkError(t, post(s, requestsURL, `{"prompt":"change home"}`), 422, "validation")
	count := pageFixture(t, s, 200, `{"ok":true,"applied":[{"op":"page.update","path":"/"}]}`)
	if w := get(s, sitePath+"/pages"); w.Code != 200 || !strings.Contains(w.Body.String(), "Home") {
		t.Fatal(w.Body)
	}
	fakeAgentUnit(t, s, "echo edit > notes.md\n"+proposalScript)
	req := `{"prompt":"change home","currentPath":"/"}`
	j := runRequest(t, s, "request1", req)
	if j.Status != jobs.Succeeded || j.Type != "llm.request" || count.Load() != 0 {
		t.Fatalf("unexpected request %v %v %s", j.Status, j.Error, j.Result)
	}
	raw, _ := json.Marshal(j)
	for _, v := range []string{"old page body", "new page body", "2-c", "dev-fixture-key"} {
		if strings.Contains(string(raw), v) {
			t.Errorf("leaked %q", v)
		}
	}
	for _, v := range []string{"notes.md", "Changed home", "page.update", `"applyState":"pending"`, `"ok":true`} {
		if !strings.Contains(string(j.Result), v) {
			t.Errorf("missing %s: %s", v, j.Result)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".couchfusion/request")); !os.IsNotExist(err) {
		t.Fatal("request folder retained")
	}
	saved := filepath.Join(s.cfg.Server.StateDir, "requests", j.ID+".json")
	if info, err := os.Stat(saved); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("missing or public proposal")
	}
	if retry := runRequest(t, s, "request1", req); retry.ID != j.ID {
		t.Fatal("request replayed")
	}
	history := func(want string) {
		w := get(s, requestsURL+"?limit=1")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"proposal":"`+want+`"`) || strings.Contains(w.Body.String(), "page body") {
			t.Fatalf("wrong history %s", w.Body)
		}
	}
	history("pending")
	endpoint := requestsURL + "/" + j.ID + "/apply"
	a := postJob(t, s, endpoint, "{}")
	if retry := postJob(t, s, endpoint, "{}"); retry.ID != a.ID || count.Load() != 1 || a.Type != "llm.request.apply" {
		t.Fatalf("apply replayed %d", count.Load())
	}
	history("applied")
	if _, err := os.Stat(saved); !os.IsNotExist(err) {
		t.Fatal("applied file still pending")
	}
	fakeAgentUnit(t, s, `grep -q 'Changed home' .couchfusion/request/conversation.json
grep -q 'applied' .couchfusion/request/conversation.json
echo '{"type":"item.completed","item":{"type":"agent_message","text":"Followed up"}}'
echo '{"type":"turn.completed"}'`)
	follow := runRequest(t, s, "request2", fmt.Sprintf(`{"prompt":"next","parentRequestId":%q}`, j.ID))
	if follow.Status != jobs.Succeeded || !strings.Contains(string(follow.Result), "Followed up") || !strings.Contains(string(follow.Result), j.ID) {
		t.Fatalf("followup failed %v %s", follow.Error, follow.Result)
	}
	checkError(t, post(s, requestsURL+"/"+follow.ID+"/apply", "{}"), 409, "conflict")
	for _, query := range []string{"0", "101", "abc"} {
		checkError(t, get(s, requestsURL+"?limit="+query), 422, "validation")
	}
	for _, body := range []string{`{"prompt":"x","parentRequestId":"missing"}`, `{"prompt":"x","currentPath":"https://elsewhere.test"}`} {
		r := tailRequest("POST", requestsURL, body)
		r.Header.Set("Idempotency-Key", "distinct")
		checkError(t, perform(s.control(true), r), 422, "validation")
	}
}

func TestPageApplyFailuresAreSafeToReplay(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		status                 int
		answer, code, proposal string
	}{
		{"revision conflict", 409, `{"ok":false,"problems":[{"message":"revision changed"}]}`, "validation", "pending"},
		{"partial", 500, `{"ok":false,"applied":[{"op":"page.update"}],"failed":{"message":"write failed"}}`, "process", "partial"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t)
			prepareSite(t, s)
			count := pageFixture(t, s, tc.status, tc.answer)
			fakeAgentUnit(t, s, proposalScript)
			j := runRequest(t, s, "key", `{"prompt":"change home"}`)
			endpoint := requestsURL + "/" + j.ID + "/apply"
			a := waitJob(t, s, dataOf[jobs.Snapshot](t, post(s, endpoint, "{}")).ID)
			if a.Status != jobs.Failed || a.Error == nil || a.Error.Code != tc.code {
				t.Fatal(a.Error)
			}
			if retry := dataOf[jobs.Snapshot](t, post(s, endpoint, "{}")); retry.ID != a.ID || count.Load() != 1 {
				t.Fatal("replayed failed apply")
			}
			if w := get(s, requestsURL); !strings.Contains(w.Body.String(), `"proposal":"`+tc.proposal+`"`) || !strings.Contains(w.Body.String(), a.ID) {
				t.Fatal(w.Body)
			}
		})
	}
}

func TestPageProposalIsolation(t *testing.T) {
	for _, tc := range []struct{ name, script string }{
		{"invalid operation", `echo '{"operations":[{"op":"page.destroy"}]}' > .couchfusion/request/operations.json`},
		{"linked proposal", `ln -s ../../package.json .couchfusion/request/operations.json`},
		{"malformed", `echo invalid > .couchfusion/request/operations.json`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t)
			root := prepareSite(t, s)
			pageFixture(t, s, 200, "{}")
			fakeAgentUnit(t, s, tc.script+"\necho '{\"type\":\"turn.completed\"}'")
			j := runRequest(t, s, "key", `{"prompt":"try"}`)
			if j.Status != jobs.Succeeded || !strings.Contains(string(j.Result), `"ok":false`) {
				t.Fatalf("unsafe proposal %v %s", j.Error, j.Result)
			}
			checkError(t, post(s, requestsURL+"/"+j.ID+"/apply", "{}"), 409, "conflict")
			if _, err := os.Stat(filepath.Join(root, "package.json")); err != nil {
				t.Fatal("cleanup followed link")
			}
		})
	}
	t.Run("linked context", func(t *testing.T) {
		s := testServer(t)
		root := prepareSite(t, s)
		pageFixture(t, s, 200, "{}")
		outside := t.TempDir()
		putFile(t, filepath.Join(outside, "request/keep"), "keep")
		if err := os.Symlink(outside, filepath.Join(root, ".couchfusion")); err != nil {
			t.Fatal(err)
		}
		fakeAgentUnit(t, s, "exit 1")
		j := runRequest(t, s, "key", `{"prompt":"change"}`)
		if j.Status != jobs.Failed || j.Error.Code != "filesystem" {
			t.Fatal("unsafe context accepted")
		}
		if _, err := os.Stat(filepath.Join(outside, "request/keep")); err != nil {
			t.Fatal("deleted user data")
		}
		if _, err := os.Stat(filepath.Join(outside, ".gitignore")); !os.IsNotExist(err) {
			t.Fatal("wrote outside workspace")
		}
	})
}
