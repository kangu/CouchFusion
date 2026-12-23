//go:build linux || darwin

package managed

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

func fakeAgentUnit(t *testing.T, s *server, body string) {
	t.Helper()
	site := s.cfg.Site("blog")
	dir := t.TempDir()
	if s.cfg.ProcessGroup == nil {
		s.cfg.ProcessGroup = map[string]config.LocalUnit{}
	}
	s.cfg.ProcessGroup[site.AgentUnit] = config.LocalUnit{
		CWD: s.cfg.AppDir("blog"), Argv: []string{script(t, filepath.Join(dir, "agent"), body)},
		StdoutAppend: filepath.Join(s.cfg.Server.StateDir, "agent-out", "blog.jsonl"),
	}
}

func TestGenerateValidatesKeyAndProjectsSafeEvents(t *testing.T) {
	s := testServer(t)
	site := fakeDev(t, s)
	prepareSite(t, s)
	s.registryQuiet = 5 * time.Millisecond
	startDev(t, s)
	fakeAgentUnit(t, s, `test -s "`+filepath.Join(s.cfg.Server.RunDir, "agent/blog.json")+`"
echo '{"type":"thread.started","thread_id":"thread-fixture"}'
echo '{"type":"turn.started"}'
echo '{"type":"item.completed","item":{"type":"command_execution","command":"cat private.txt","aggregated_output":"private output"}}'
echo '{"type":"item.completed","item":{"type":"reasoning","text":"private reasoning"}}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"Done"}}'
echo '{"type":"turn.completed","usage":{"input_tokens":10,"cached_input_tokens":3,"output_tokens":2}}'
echo '<template>test</template>' > app/components/content/NewCard.vue`)
	endpoint := componentsURL + "/generate"
	checkError(t, post(s, endpoint, `{"prompt":"generate"}`), 422, "validation")
	send := func() jobs.Snapshot {
		r := tailRequest("POST", endpoint, `{"prompt":"generate"}`)
		r.Header.Set("Idempotency-Key", "same")
		return dataOf[jobs.Snapshot](t, perform(s.control(true), r))
	}
	initial := send()
	if duplicate := send(); duplicate.ID != initial.ID {
		t.Fatal("duplicate agent job")
	}
	j := waitJob(t, s, initial.ID)
	raw, _ := json.Marshal(j)
	if j.Status != jobs.Succeeded || strings.Contains(string(raw), "private") || !strings.Contains(string(j.Result), `"componentId":"new-card"`) || !strings.Contains(string(j.Result), `"cachedInputTokens":3`) || !strings.Contains(string(j.Result), "thread-fixture") {
		t.Fatalf("invalid result %v %s", j.Error, j.Result)
	}
	for _, file := range []string{filepath.Join(s.cfg.Server.RunDir, "agent/blog.json"), s.marker(site.ID)} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("run artifacts left behind", file)
		}
	}
	if duplicate := send(); duplicate.ID != initial.ID {
		t.Fatal("terminal retry started another job")
	}
}

func TestManagedAgentPolicyFailsClosed(t *testing.T) {
	for _, tc := range []struct{ name, script, code string }{
		{"sandbox", `echo '{"type":"error","message":"Sandbox unavailable: landlock"}'
echo '{"type":"turn.completed"}'`, "process"},
		{"early exit", `echo '{"type":"turn.started"}'`, "process"},
		{"dependencies", `echo 'changed' > package.json
echo '{"type":"turn.completed"}'`, "validation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t)
			root := prepareSite(t, s)
			sent := filepath.Join(t.TempDir(), "sent")
			fakeAgentUnit(t, s, fmt.Sprintf("echo attempt >> %q\n%s", sent, tc.script))
			r := tailRequest("POST", componentsURL+"/generate", `{"prompt":"try once"}`)
			r.Header.Set("Idempotency-Key", "1")
			j := waitJob(t, s, dataOf[jobs.Snapshot](t, perform(s.control(true), r)).ID)
			if j.Status != jobs.Failed || j.Error == nil || j.Error.Code != tc.code {
				t.Fatalf("wrong failure %+v", j)
			}
			if b, err := os.ReadFile(sent); err != nil || string(b) != "attempt\n" {
				t.Fatal("agent reran without its sandbox")
			}
			if tc.name == "dependencies" {
				if b, _ := os.ReadFile(filepath.Join(root, "package.json")); string(b) != "changed\n" || !strings.Contains(string(j.Result), "package.json") {
					t.Fatal("did not preserve change for review")
				}
			}
		})
	}
}

func TestBuilderMetadataForUnionProps(t *testing.T) {
	setup := `<script setup lang="ts">
defineProps<{
  tone?: 'light' | 'dark'
}>()
</script>`
	if warnings := lintBuilder(setup); len(warnings) != 1 || !strings.Contains(warnings[0], "tone") {
		t.Fatal(warnings)
	}
	if warnings := lintBuilder(`<script lang="ts">export const builderFieldMeta={tone:{type:"select",options:[]}}</script>` + setup); len(warnings) != 0 {
		t.Fatal(warnings)
	}
}

func TestAgentSpecIsPrivateAndCancelledProcessIsStopped(t *testing.T) {
	s := testServer(t)
	prepareSite(t, s)
	fakeAgentUnit(t, s, "exec sleep 60")
	r := tailRequest("POST", componentsURL+"/generate", `{"prompt":"test"}`)
	r.Header.Set("Idempotency-Key", "cancel")
	j := dataOf[jobs.Snapshot](t, perform(s.control(true), r))
	file := filepath.Join(s.cfg.Server.RunDir, "agent/blog.json")
	deadline := time.Now().Add(2 * time.Second)
	for {
		st, _ := s.units.state(t.Context(), s.cfg.Site("blog").AgentUnit)
		if st.running() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("process-group spec permissions %v %v", info, err)
	}
	post(s, "/api/v1/jobs/"+j.ID+"/cancel", "{}")
	if waitJob(t, s, j.ID).Status != jobs.Cancelled {
		t.Fatal("job did not cancel")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("spec left on disk")
	}
	if st, _ := s.units.state(t.Context(), s.cfg.Site("blog").AgentUnit); st.running() {
		t.Fatal("agent left running")
	}
}
