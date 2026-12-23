#!/usr/bin/env bash
# Local smoke test of couchfusion-server on macOS/Linux (process_group runner, fake dev server,
# fake codex). Usage: CF_SERVER_BIN=/absolute/path/to/server ./run-local.sh [empty-workdir]
# Without a binary override, build and run the Rust reference.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
SERVER_DIR=$(cd "$HERE/../.." && pwd)
WORK=${1:-$(mktemp -d)}
: "${WORK:?}"
mkdir -p "$WORK"
WORK=$(cd "$WORK" && pwd)
[ -z "$(ls -A "$WORK")" ] || { echo "Use a fresh, empty smoke directory" >&2; exit 1; }
BIN=${CF_SERVER_BIN:-}
if [ -z "$BIN" ]; then
  (cd "$SERVER_DIR" && cargo build --locked -q)
  BIN=${CARGO_TARGET_DIR:-"$SERVER_DIR/target"}/debug/couchfusion-server
fi
BIN=$(cd "$(dirname "$BIN")" && pwd)/$(basename "$BIN")
[ -x "$BIN" ] || { echo "Server binary is not executable" >&2; exit 1; }
read -r CP SLOT DEV < <(python3 - <<'PY'
import socket
sockets = [socket.socket() for _ in range(3)]
for sock in sockets:
    sock.bind(("127.0.0.1", 0))
print(*(sock.getsockname()[1] for sock in sockets))
PY
)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_ALLOW_PROTOCOL=file
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY
HOSTNAME_TS=hetzner1.tailb7471b.ts.net
LOGIN=smoke@example.com
pass=0; fail=0
ok() { echo "  ok   $*"; pass=$((pass+1)); }
bad() { echo "  FAIL $*"; fail=$((fail+1)); }
expect() { local what=$1 want=$2 got=$3; if [ "$got" = "$want" ]; then ok "$what ($got)"; else bad "$what: want $want, got $got"; fi; }

mkdir -p "$WORK/ws/apps/demo" "$WORK/state/agent-out" "$WORK/run/agent" "$WORK/run/dev" "$WORK/spa"
APP=$WORK/ws/apps/demo
mkdir -p "$APP/app/components/content" "$APP/app/content-builder" "$APP/app/pages"
for name in Phil NetworkHero Card{A..L}; do
  printf '<script setup lang="ts">defineProps<{ title?: string }>()</script>\n<template><section>%s {{ title }}</section></template>\n' "$name" > "$APP/app/components/content/$name.vue"
done
echo '{"name":"demo","scripts":{"dev":"nuxt dev","registry:build":"x"}}' > "$APP/package.json"
echo '<!doctype html><html><head><script>window.x=1</script></head><body>spa</body></html>' > "$WORK/spa/index.html"
git -C "$APP" init -q -b main && git -C "$APP" add -A && git -C "$APP" -c user.name=t -c user.email=t@t commit -qm init
REMOTE=$WORK/remote.git
git init -q --bare -b main "$REMOTE"
git -C "$APP" remote add origin "file://$REMOTE"

cat > "$WORK/server.toml" <<TOML
[server]
state_dir = "$WORK/state"
run_dir = "$WORK/run"
spa_dir = "$WORK/spa"
public_host = "$HOSTNAME_TS"
control_port = $CP
runner = "process_group"
dev_ready_timeout_secs = 20
registry_timeout_secs = 8
[auth]
allowed_logins = ["$LOGIN"]
[workspace]
id = "hetzner1"
name = "hetzner1"
root = "$WORK/ws"
repos = ["apps/demo"]
[toolchain]
git = "/usr/bin/git"
bun = "/usr/bin/false"
systemctl = "$HERE/fake-systemctl.sh"
journalctl = "$HERE/fake-journalctl.sh"
[services]
units = ["kangu.service", "cf-dev@demo.service"]
[git]
allow_file_remotes = true
[[git.remotes]]
repo = "apps/demo"
url = "file://$REMOTE"
branches = ["main"]
[[sites]]
id = "demo"
slot_port = $SLOT
dev_port = $DEV
dev_unit = "cf-dev@demo.service"
agent_unit = "cf-agent@demo.service"
[process_group."cf-dev@demo.service"]
argv = ["python3", "$HERE/fake-dev.py"]
cwd = "$APP"
env_files = ["$WORK/run/dev/demo.env"]
[process_group."cf-agent@demo.service"]
argv = ["$BIN", "agent-runner", "--app", "demo", "--spec-dir", "$WORK/run/agent", "--workspace", "$WORK/ws", "--codex", "$HERE/fake-codex.sh"]
cwd = "$WORK"
stdout_append = "$WORK/state/agent-out/demo.jsonl"
[process_group."cf-registry@demo.service"]
argv = ["python3", "$HERE/fake-dev.py", "--once"]
cwd = "$APP"
TOML

"$BIN" serve --config "$WORK/server.toml" > "$WORK/server.log" 2>&1 &
SPID=$!
cleanup() {
  if [ -S "ts-$CP.sock" ]; then
    curl -s --max-time 5 --unix-socket "ts-$CP.sock" -H "X-Forwarded-Host: $HOSTNAME_TS:$CP" \
      -H "Tailscale-User-Login: $LOGIN" -H 'Content-Type: application/json' -d '{}' \
      http://localhost/api/v1/workspaces/hetzner1/sites/demo/dev/stop >/dev/null || true
  fi
  kill "$SPID" 2>/dev/null || true
  wait "$SPID" 2>/dev/null || true
}
trap cleanup EXIT
for _ in $(seq 1 50); do curl -s -o /dev/null "http://127.0.0.1:$CP/" && break; sleep 0.1; done

cd "$WORK/run"   # sockets are addressed relatively (macOS sun_path limit)
SOCK=ts-$CP.sock
TS=(--unix-socket "$SOCK" -H "X-Forwarded-Host: $HOSTNAME_TS:$CP" -H "Tailscale-User-Login: $LOGIN")
U=http://localhost/api/v1
J=(-H 'Content-Type: application/json')
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
field() { jq -r ".data.$1 // empty"; }

echo "== auth and guards"
expect "tcp without cookie → 401" 401 "$(code http://127.0.0.1:$CP/api/v1/bootstrap)"
expect "tailnet wrong login → 401" 401 "$(code --unix-socket "$SOCK" -H "X-Forwarded-Host: $HOSTNAME_TS:$CP" -H 'Tailscale-User-Login: evil@x' $U/bootstrap)"
expect "tailnet bad host → 403" 403 "$(code --unix-socket "$SOCK" -H "X-Forwarded-Host: evil.example:$CP" -H "Tailscale-User-Login: $LOGIN" $U/bootstrap)"
expect "tailnet bootstrap → 200" 200 "$(code "${TS[@]}" $U/bootstrap)"
curl -s "${TS[@]}" $U/bootstrap | jq -e --arg o "https://$HOSTNAME_TS:$SLOT" '.data.devOrigins == [$o]' >/dev/null && ok "bootstrap devOrigins per caller (tailnet)" || bad "bootstrap devOrigins"
curl -s "${TS[@]}" $U/bootstrap | jq -e '.data.capabilities as $c | ["component-trash","component-source","registry-rebuild","services"] | all(. as $x | $c | index($x))' >/dev/null && ok "bootstrap Phase 2 capabilities" || bad "bootstrap capabilities"
LINK=$("$BIN" login-url --config "$WORK/server.toml" 2>/dev/null | sed -E "s#http://localhost:[0-9]+#http://127.0.0.1:$CP#")
JAR=$WORK/jar; rm -f "$JAR"
expect "login-url exchange → 303" 303 "$(code -c "$JAR" "$LINK")"
expect "login-url reuse → 401" 401 "$(code "$LINK")"
expect "tcp with cookie → 200" 200 "$(code -b "$JAR" http://127.0.0.1:$CP/api/v1/workspaces)"
curl -s -b "$JAR" http://127.0.0.1:$CP/api/v1/bootstrap | grep -q "\"http://127.0.0.1:$SLOT\"" && ok "bootstrap devOrigins per caller (tunnel)" || bad "tunnel devOrigins"
expect "mutation same-site → 403" 403 "$(code "${TS[@]}" "${J[@]}" -H 'Sec-Fetch-Site: same-site' -X POST -d '{}' $U/workspaces/hetzner1/sites/demo/dev/start)"
expect "mutation wrong origin → 403" 403 "$(code "${TS[@]}" "${J[@]}" -H "Origin: https://$HOSTNAME_TS:$SLOT" -X POST -d '{}' $U/workspaces/hetzner1/sites/demo/dev/start)"
expect "mutation without json → 415" 415 "$(code "${TS[@]}" -X POST -d '{}' $U/workspaces/hetzner1/sites/demo/dev/start)"
expect "unknown api route → 404" 404 "$(code "${TS[@]}" $U/nope)"
curl -s -D - "${TS[@]}" http://localhost/workspaces/x -o "$WORK/spa.html" | grep -qi "content-security-policy: .*nonce-" && ok "SPA fallback with nonce CSP" || bad "SPA CSP"
grep -q '<script nonce=' "$WORK/spa.html" && ok "nonce injected" || bad "nonce injection"

echo "== workspace and registry"
expect "workspace detail" 200 "$(code "${TS[@]}" $U/workspaces/hetzner1)"
expect "components (manifest missing before dev)" 200 "$(code "${TS[@]}" $U/workspaces/hetzner1/sites/demo/components)"

echo "== dev session"
curl -s "${TS[@]}" -N "$U/workspaces/hetzner1/sites/demo/events" > "$WORK/events.sse" &
EVPID=$!
curl -s -b "$JAR" -N "http://127.0.0.1:$CP/api/v1/workspaces/hetzner1/sites/demo/events" > "$WORK/events-tunnel.sse" &
EVPID2=$!
MUT=("${TS[@]}" "${J[@]}" -H "Origin: https://$HOSTNAME_TS:$CP" -H 'Sec-Fetch-Site: same-origin')
expect "dev start → 202" 202 "$(code "${MUT[@]}" -X POST -d '{}' $U/workspaces/hetzner1/sites/demo/dev/start)"
st=""
for _ in $(seq 1 60); do st=$(curl -s "${TS[@]}" $U/workspaces/hetzner1/sites/demo/dev | field status); [ "$st" = ready ] && break; sleep 0.25; done
expect "dev becomes ready (control ping with token)" ready "$st"
grep -q '^CF_DEV_PORT=' "$WORK/run/dev/demo.env" && grep -q '^COUCHFUSION_CONTROL_TOKEN=' "$WORK/run/dev/demo.env" && ok "dev env file written" || bad "dev env file"
grep -qx "COUCHFUSION_AGENT_MARKER=$WORK/run/dev/demo.agent-running" "$WORK/run/dev/demo.env" && ok "dev env carries the agent marker path" || bad "agent marker env"
for _ in $(seq 1 30); do [ -f "$APP/app/content-builder/component-definitions.json" ] && break; sleep 0.2; done
sleep 0.5
curl -s "${TS[@]}" $U/workspaces/hetzner1/sites/demo/components | grep -q '"status":"ready"' && ok "registry ready" || bad "registry"

echo "== slot proxy"
SL=(--unix-socket "ts-$SLOT.sock" -H "X-Forwarded-Host: $HOSTNAME_TS:$SLOT" -H "Tailscale-User-Login: $LOGIN")
H=$(curl -s -D - "${SL[@]}" -H 'Cookie: cf_cp_s=secret; AuthSession=keep' http://localhost/some/page)
echo "$H" | grep -q '"host": "127.0.0.1:'"$DEV"'"' && ok "Host rewritten" || bad "Host rewrite"
echo "$H" | grep -q '"cookie": "AuthSession=keep"' && ok "session cookie stripped" || bad "cookie strip"
echo "$H" | grep -qi 'tailscale-user-login' && bad "tailscale header leaked" || ok "tailscale headers stripped"
echo "$H" | grep -qi '^x-frame-options' && bad "x-frame-options kept" || ok "x-frame-options removed"
echo "$H" | grep -qi "content-security-policy: frame-ancestors 'self' https://$HOSTNAME_TS:$CP" && ok "frame-ancestors set" || bad "frame-ancestors"
CE=$(curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip, br' "${SL[@]}" http://localhost/some/page | tr -d '\r' | grep -i '^content-encoding:' || true)
[ -n "$CE" ] && ok "slot compresses ($CE)" || bad "slot compression"
expect "slot requires auth" 401 "$(code --unix-socket "ts-$SLOT.sock" -H "X-Forwarded-Host: $HOSTNAME_TS:$SLOT" http://localhost/)"
WS=$(python3 - "ts-$SLOT.sock" "$HOSTNAME_TS:$SLOT" "$LOGIN" <<'PY'
import socket, sys
s = socket.socket(socket.AF_UNIX); s.connect(sys.argv[1]); s.settimeout(5)
s.sendall(f"GET /_nuxt/ HTTP/1.1\r\nHost: localhost\r\nX-Forwarded-Host: {sys.argv[2]}\r\nTailscale-User-Login: {sys.argv[3]}\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n".encode())
head = b""
while b"\r\n\r\n" not in head:
    head += s.recv(1)
s.sendall(b"ping")
print(head.split(b"\r\n")[0].decode(), s.recv(100).decode())
PY
)
echo "$WS" | grep -q "101.*echo:ping" && ok "websocket passthrough ($WS)" || bad "websocket: $WS"

echo "== component usage and delete"
SHA=$(curl -s "${TS[@]}" $U/workspaces/hetzner1/sites/demo/components/phil/usage | field sha256)
[ ${#SHA} = 64 ] && ok "usage sha256" || bad "usage: $SHA"
curl -s "${TS[@]}" $U/workspaces/hetzner1/sites/demo/components/network-hero/usage | jq -e '.data.pages[0].id == "page-/"' >/dev/null && ok "usage pages via control route" || bad "usage pages"
expect "delete with wrong sha → 409" 409 "$(code "${MUT[@]}" -X DELETE -d '{"expectedSha256":"00","acknowledgeUsage":true}' $U/workspaces/hetzner1/sites/demo/components/phil)"
NSHA=$(curl -s "${TS[@]}" $U/workspaces/hetzner1/sites/demo/components/network-hero/usage | field sha256)
expect "delete used component unacknowledged → 409" 409 "$(code "${MUT[@]}" -X DELETE -d "{\"expectedSha256\":\"$NSHA\",\"acknowledgeUsage\":false}" $U/workspaces/hetzner1/sites/demo/components/network-hero)"
JOB=$(curl -s "${MUT[@]}" -X DELETE -d "{\"expectedSha256\":\"$SHA\",\"acknowledgeUsage\":true}" $U/workspaces/hetzner1/sites/demo/components/phil | field id)
js=""
for _ in $(seq 1 60); do js=$(curl -s "${TS[@]}" $U/jobs/$JOB | jq -r .data.status); [ "$js" = succeeded ] || [ "$js" = failed ] && break; sleep 0.25; done
expect "delete job" succeeded "$js"
[ -f "$WORK/state/trash/$JOB/app/components/content/Phil.vue" ] && [ ! -f "$APP/app/components/content/Phil.vue" ] && ok "file moved to trash" || bad "trash"
curl -s "${TS[@]}" $U/workspaces/hetzner1/sites/demo/components | grep -q '"id":"phil"' && bad "phil still registered" || ok "registry no longer lists phil"
# Consume the whole replay. With pipefail, grep -q can close the pipe after
# the first event and make curl report a write error on later events.
if curl -fsS "${TS[@]}" "$U/jobs/$JOB" -o "$WORK/job.json" &&
   curl -fsS "${TS[@]}" -N --max-time 2 "$U/jobs/$JOB/events" -o "$WORK/job.sse" &&
   python3 - "$WORK/job.json" "$WORK/job.sse" <<'PY'
import json, sys
from pathlib import Path

expected = json.loads(Path(sys.argv[1]).read_text())["data"]["events"]
actual = []
for block in Path(sys.argv[2]).read_text().strip().split("\n\n"):
    fields = dict(line.split(": ", 1) for line in block.splitlines())
    event = json.loads(fields["data"])
    if fields["event"] != "job" or int(fields["id"]) != event["id"]:
        sys.exit("Incorrect SSE event type or ID")
    actual.append(event)
if not expected or actual != expected:
    sys.exit("Incomplete or out-of-order SSE replay")
PY
then ok "job SSE replay"
else bad "job SSE"
fi

waitjob() { local id=$1 st=""; for _ in $(seq 1 80); do st=$(curl -s "${TS[@]}" $U/jobs/$id | jq -r .data.status); [ "$st" = succeeded ] || [ "$st" = failed ] && break; sleep 0.25; done; echo "$st"; }
C=$U/workspaces/hetzner1/sites/demo/components
CONTENT=$APP/app/components/content

echo "== source"
SRC=$(curl -s "${TS[@]}" $C/network-hero/source)
echo "$SRC" | jq -e '.data.path == "app/components/content/NetworkHero.vue" and .data.truncated == false and (.data.content|length) > 100 and (.data.sha256|length) == 64 and .data.size > 100' >/dev/null && ok "component source" || bad "source: $(echo "$SRC" | head -c 200)"
expect "source of unknown component → 404" 404 "$(code "${TS[@]}" $C/nope/source)"

echo "== trash and restore"
TR=$(curl -s "${TS[@]}" $C/trash)
echo "$TR" | jq -e --arg j "$JOB" '.data[0].trashId == $j and .data[0].componentId == "phil" and .data[0].source == "app/components/content/Phil.vue" and .data[0].restorable == true' >/dev/null && ok "trash lists phil (restorable)" || bad "trash: $TR"
RJ=$(curl -s "${MUT[@]}" -X POST -d '{}' $C/trash/$JOB/restore | field id)
expect "restore job" succeeded "$(waitjob "$RJ")"
cmp -s "$CONTENT/Phil.vue" "$WORK/state/trash/$JOB/app/components/content/Phil.vue" && ok "file restored (trashed copy kept)" || bad "restore file"
curl -s "${TS[@]}" $C | grep -q '"id":"phil"' && ok "registry lists phil again" || bad "registry after restore"
curl -s "${TS[@]}" $U/jobs/$RJ | jq -e '.data.result.componentId == "phil"' >/dev/null && ok "restore result" || bad "restore result"
expect "restore twice → 409" 409 "$(code "${MUT[@]}" -X POST -d '{}' $C/trash/$JOB/restore)"
expect "restore unknown → 404" 404 "$(code "${MUT[@]}" -X POST -d '{}' $C/trash/nope/restore)"
SHA2=$(curl -s "${TS[@]}" $C/phil/usage | field sha256)
J2=$(curl -s "${MUT[@]}" -X DELETE -d "{\"expectedSha256\":\"$SHA2\",\"acknowledgeUsage\":true}" $C/phil | field id)
expect "second delete" succeeded "$(waitjob "$J2")"
echo '<template>other</template>' > "$CONTENT/Phil.vue"
curl -s "${TS[@]}" $C/trash | jq -e --arg j "$J2" '.data[] | select(.trashId == $j) | .restorable == false and (.problem | test("already exists"))' >/dev/null && ok "trash entry not restorable while a file exists" || bad "restorable flag"
expect "restore onto an existing file → 409" 409 "$(code "${MUT[@]}" -X POST -d '{}' $C/trash/$J2/restore)"
grep -q 'other' "$CONTENT/Phil.vue" && ok "existing file untouched" || bad "existing file overwritten"
rm -f "$CONTENT/Phil.vue"; sleep 1
RJ2=$(curl -s "${MUT[@]}" -X POST -d '{}' $C/trash/$J2/restore | field id)
expect "restore after removing the file" succeeded "$(waitjob "$RJ2")"

echo "== registry rebuild"
RB=$(curl -s "${MUT[@]}" -X POST -d '{}' $C/registry/rebuild | field id)
expect "rebuild job (cf-registry oneshot)" succeeded "$(waitjob "$RB")"
curl -s "${TS[@]}" $U/jobs/$RB | jq -e '.data.result.components >= 14' >/dev/null && ok "rebuild result counts components" || bad "rebuild result"

echo "== generate (fake codex)"
expect "generate without Idempotency-Key → 422" 422 "$(code "${MUT[@]}" -X POST -d '{"prompt":"pricing table"}' $U/workspaces/hetzner1/sites/demo/components/generate)"
GJ=$(curl -s "${MUT[@]}" -H 'Idempotency-Key: k1' -X POST -d '{"prompt":"pricing table"}' $U/workspaces/hetzner1/sites/demo/components/generate | field id)
GJ2=$(curl -s "${MUT[@]}" -H 'Idempotency-Key: k1' -X POST -d '{"prompt":"pricing table"}' $U/workspaces/hetzner1/sites/demo/components/generate | field id)
if [ -n "$GJ" ] && [ "$GJ" != null ] && [ "$GJ" = "$GJ2" ]; then
  ok "idempotent retry returns same job"
else
  bad "invalid or mismatched generation job IDs"
fi
MARK=$WORK/run/dev/demo.agent-running; seen=no
for _ in $(seq 1 20); do [ -f "$MARK" ] && { seen=yes; break; }; sleep 0.1; done
expect "agent marker exists while generating" yes "$seen"
for _ in $(seq 1 120); do js=$(curl -s "${TS[@]}" $U/jobs/$GJ | jq -r .data.status); [ "$js" = succeeded ] || [ "$js" = failed ] && break; sleep 0.25; done
expect "generate job" succeeded "$js"
R=$(curl -s "${TS[@]}" $U/jobs/$GJ)
echo "$R" | jq -e '.data.result.componentId == "pricing-table"' >/dev/null && ok "generated componentId" || bad "componentId: $R"
echo "$R" | grep -q 'prop `tone`' && ok "builderFieldMeta lint warning" || bad "lint"
echo "$R" | grep -q 'cat app/components' && bad "raw command leaked" || ok "raw command hidden"
echo "$R" | jq -e '.data.result.usage == {"inputTokens":100,"cachedInputTokens":30,"outputTokens":20}' >/dev/null && ok "usage captured" || bad "usage: $(echo "$R" | jq -c .data.result.usage)"
echo "$R" | jq -e '[.data.events[].code] | index("codex.usage")' >/dev/null && ok "codex.usage event" || bad "codex.usage event"
[ ! -e "$MARK" ] && ok "agent marker removed after the job" || bad "agent marker left behind"

echo "== git"
expect "repos" 200 "$(code "${TS[@]}" $U/workspaces/hetzner1/repos)"
ST=$(curl -s "${TS[@]}" "$U/workspaces/hetzner1/repos/apps%2Fdemo/status")
echo "$ST" | grep -q 'PricingTable.vue' && ok "status lists new file" || bad "status: $ST"
HEAD=$(echo "$ST" | jq -r .data.head.sha)
expect "diff" 200 "$(code "${TS[@]}" "$U/workspaces/hetzner1/repos/apps%2Fdemo/diff?path=app/components/content/PricingTable.vue")"
CJ=$(curl -s "${MUT[@]}" -X POST -d "{\"message\":\"Add pricing table\",\"paths\":[\"app/components/content/PricingTable.vue\"],\"expectedHead\":\"$HEAD\"}" "$U/workspaces/hetzner1/repos/apps%2Fdemo/commit" | field id)
for _ in $(seq 1 40); do js=$(curl -s "${TS[@]}" $U/jobs/$CJ | jq -r .data.status); [ "$js" = succeeded ] || [ "$js" = failed ] && break; sleep 0.25; done
expect "commit job" succeeded "$js"
git -C "$APP" log -1 --format=%B | grep -q 'Committed-Via: couchfusion-cp' && ok "commit trailer" || bad "trailer"

echo "== git remote (fetch / pull / push)"
G="$U/workspaces/hetzner1/repos/apps%2Fdemo"
waitjob() { local id=$1 st=""; for _ in $(seq 1 60); do st=$(curl -s "${TS[@]}" $U/jobs/$id | jq -r .data.status); [ "$st" = succeeded ] || [ "$st" = failed ] && break; sleep 0.25; done; echo "$st"; }
curl -s "${TS[@]}" $U/workspaces/hetzner1/repos | jq -e '.data[0].pushBranches == ["main"] and (.data[0] | has("upstream") | not)' >/dev/null && ok "repo lists push branches, no upstream yet" || bad "repo summary remote state"
expect "push needs typed confirmation" 422 "$(code "${MUT[@]}" -X POST -d '{"branch":"main","confirm":"nope"}' $G/push)"
expect "push only the checked-out branch" 422 "$(code "${MUT[@]}" -X POST -d '{"branch":"other","confirm":"other"}' $G/push)"
PJ=$(curl -s "${MUT[@]}" -X POST -d '{"branch":"main","confirm":"main"}' $G/push | field id)
expect "push job" succeeded "$(waitjob "$PJ")"
[ "$(git -C "$REMOTE" rev-parse main)" = "$(git -C "$APP" rev-parse HEAD)" ] && ok "remote has the pushed commit" || bad "remote head differs"
curl -s "${TS[@]}" $G/status | jq -e '.data.upstream == "origin/main" and .data.ahead == 0 and .data.behind == 0' >/dev/null && ok "upstream tracked after push" || bad "upstream: $(curl -s "${TS[@]}" $G/status | jq -c '.data|{upstream,ahead,behind}')"
git clone -q "$REMOTE" "$WORK/other" && echo x > "$WORK/other/elsewhere.txt" && git -C "$WORK/other" add elsewhere.txt && git -C "$WORK/other" -c user.name=t -c user.email=t@t commit -qm elsewhere && git -C "$WORK/other" push -q origin main
FJ=$(curl -s "${MUT[@]}" -X POST -d '{}' $G/fetch | field id)
expect "fetch job" succeeded "$(waitjob "$FJ")"
curl -s "${TS[@]}" $G/status | jq -e '.data.behind == 1' >/dev/null && ok "fetch shows 1 behind" || bad "behind after fetch"
LJ=$(curl -s "${MUT[@]}" -X POST -d '{}' $G/pull | field id)
expect "pull job (ff-only)" succeeded "$(waitjob "$LJ")"
[ -f "$APP/elsewhere.txt" ] && [ "$(git -C "$APP" rev-parse HEAD)" = "$(git -C "$REMOTE" rev-parse main)" ] && ok "pull fast-forwarded" || bad "pull did not fast-forward"
git -C "$APP" remote set-url origin "file://$WORK/evil.git"
expect "tampered remote URL refused" 422 "$(code "${MUT[@]}" -X POST -d '{}' $G/fetch)"
git -C "$APP" remote set-url origin "file://$REMOTE"

echo "== services (read-only)"
SV=$(curl -s "${TS[@]}" $U/services)
echo "$SV" | jq -e '(.data|length) == 2 and .data[0].unit == "kangu.service" and .data[0].activeState == "active" and .data[0].mainPid == 4242 and .data[0].kind == "adopted" and .data[0].since == "2026-10-29T18:53:20Z" and .data[0].user == "radu" and .data[1].kind == "dev" and .data[1].activeState == "inactive" and (.data[1] | has("mainPid") | not)' >/dev/null && ok "services list" || bad "services: $SV"
LG=$(curl -s "${TS[@]}" "$U/services/kangu.service/logs?lines=50")
echo "$LG" | jq -e '(.data|length) == 2 and .data[0].text == "started kangu" and .data[1].stream == "stderr" and .data[0].time == "2026-10-29T18:53:20Z"' >/dev/null && ok "service logs" || bad "logs: $LG"
echo "$LG" | grep -q 'c2VjcmV0dG9rZW4' && bad "session cookie leaked in logs" || ok "service logs redacted"
expect "logs of a unit outside the allowlist → 404" 404 "$(code "${TS[@]}" $U/services/ssh.service/logs)"
expect "logs lines out of range → 422" 422 "$(code "${TS[@]}" "$U/services/kangu.service/logs?lines=5000")"

echo "== site SSE"
sleep 0.5; kill $EVPID $EVPID2 2>/dev/null || true
grep -q '"type":"dev.status"' "$WORK/events.sse" && grep -q '"type":"registry.changed"' "$WORK/events.sse" && grep -q '"type":"job"' "$WORK/events.sse" && ok "site stream carried dev.status, registry.changed and job" || bad "site SSE"
grep -q '"type":"log"' "$WORK/events.sse" && ok "site stream carried dev logs" || bad "dev logs"
grep -q "\"url\":\"http://127.0.0.1:$SLOT\"" "$WORK/events-tunnel.sse" && ! grep -q "\"url\":\"https://" "$WORK/events-tunnel.sse" && ok "tunnel SSE dev.url is the tunnel origin" || bad "tunnel SSE dev.url"
grep -q "\"url\":\"https://$HOSTNAME_TS:$SLOT\"" "$WORK/events.sse" && ok "tailnet SSE dev.url is the tailnet origin" || bad "tailnet SSE dev.url"

echo "== dev stop"
expect "dev stop → 202" 202 "$(code "${MUT[@]}" -X POST -d '{}' $U/workspaces/hetzner1/sites/demo/dev/stop)"
expect "slot shows boot page when down" 503 "$(code "${SL[@]}" -H 'Accept: text/html' http://localhost/)"

echo; echo "passed $pass, failed $fail  (work dir: $WORK, server log: $WORK/server.log)"
[ $fail -eq 0 ]
