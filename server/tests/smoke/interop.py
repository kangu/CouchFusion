#!/usr/bin/env python3
"""Exercise the Rust -> Go -> Rust boundary on one temporary managed database.

Usage: python3 interop.py /path/to/rust-binary /path/to/go-binary
Only stdlib, fake site data and loopback listeners are used.
"""
from contextlib import contextmanager, closing
from http.client import HTTPConnection
from pathlib import Path
from tempfile import TemporaryDirectory
from urllib.parse import urlsplit
import json
import socket
import sqlite3
import subprocess
import sys
import time

HERE = Path(__file__).resolve().parent
API = "/api/v1"
WS = "/workspaces/demo"
SITE = WS + "/sites/blog"


def ports(n):
    reserved = [socket.socket() for _ in range(n)]
    try:
        for sock in reserved:
            sock.bind(("127.0.0.1", 0))
        return [s.getsockname()[1] for s in reserved]
    finally:
        for sock in reserved:
            sock.close()


def setup(root):
    cp, slot, dev, prod = ports(4)
    for name in ("spa", "run", "state", "build", "www/releases", "ws/layers", "ws/apps/blog/app/content-builder",
                 "ws/apps/blog/app/components/content", "ws/apps/blog/node_modules"):
        (root / name).mkdir(parents=True)
    (root / "spa/index.html").write_text("<script>fixture()</script>")
    app = root / "ws/apps/blog"
    (app / "package.json").write_text('{"name":"example-blog","scripts":{"dev":"nuxt dev","registry:build":"fixture"}}')
    (app / "app/components/content/Hero.vue").write_text("<template>Sample</template>\n")
    (app / "bun.lock").touch()
    subprocess.run([sys.executable, HERE / "fake-dev.py", "--once"], cwd=app, check=True,
                   stdout=subprocess.DEVNULL)
    for args in (["init", "-q", "-b", "main"], ["add", "-A"], ["commit", "-qm", "example"]):
        subprocess.run(["git", "-c", "core.hooksPath=/dev/null", "-c", "user.name=Fixture",
                        "-c", "user.email=demo@example.test", *args], cwd=app, check=True,
                       env={"HOME": "/nonexistent", "PATH": "/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM": "1"})
    (app / "New file.txt").write_text("addition\n")
    config = root / "server.toml"
    config.write_text(f"""
[server]
state_dir="{root}/state"
run_dir="{root}/run"
spa_dir="{root}/spa"
public_host="fixture.example.test"
control_port={cp}
runner="process_group"
unix_listeners=false
[auth]
allowed_logins=[]
[workspace]
id="demo"
name="Example workspace"
root="{root}/ws"
repos=["apps/blog"]
[toolchain]
bun="{sys.executable}"
codex="{HERE}/fake-codex.sh"
systemctl="{HERE}/fake-systemctl.sh"
journalctl="{HERE}/fake-journalctl.sh"
[services]
units=["kangu.service","cf-dev@blog.service"]
[[sites]]
id="blog"
slot_port={slot}
dev_port={dev}
dev_unit="cf-dev@blog.service"
agent_unit="cf-agent@blog.service"
[sites.prod]
unit="cf-site@blog.service"
build_unit="cf-build@blog.service"
port={prod}
www_dir="{root}/www"
build_dir="{root}/build"
min_memory_mib=0
min_disk_gib=0
[process_group."cf-build@blog.service"]
argv=["/bin/sh","-ec","cd next/apps/blog && mkdir -p .output/server && echo fixture > .output/server/index.mjs"]
cwd="{root}/build"
[process_group."cf-site@blog.service"]
argv=["{sys.executable}","-m","http.server","{prod}","--bind","127.0.0.1","--directory","current"]
cwd="{root}/www"
[process_group."cf-dev@blog.service"]
argv=["{sys.executable}", "{HERE}/fake-dev.py"]
cwd="{app}"
env_files=["{root}/run/dev/blog.env"]
[process_group."cf-agent@blog.service"]
argv=["{root}/runner", "agent-runner", "--app", "blog", "--spec-dir", "{root}/run/agent", "--workspace", "{root}/ws", "--codex", "{HERE}/fake-codex.sh"]
cwd="{root}"
stdout_append="{root}/state/agent-out/blog.jsonl"
""")
    return config, cp


def link(binary, config):
    output = subprocess.check_output([binary, "login-url", "--config", config],
                                     stderr=subprocess.DEVNULL, text=True, timeout=10)
    url = urlsplit(output.strip())
    assert url.path == "/auth/exchange"
    return url.path + "?" + url.query


def request(port, path, cookie="", headers=None, status=200):
    with closing(HTTPConnection("127.0.0.1", port, timeout=5)) as client:
        client.request("GET", path, headers={"Cookie": cookie, **(headers or {})})
        response = client.getresponse()
        body = response.read()
        if response.status != status:
            raise AssertionError(f"{path.split('?')[0]} returned {response.status}, expected {status}")
        return body, response.headers


def exchange(port, path):
    _, headers = request(port, path, status=303)
    request(port, path, status=401)
    assert headers["Location"] == "/" and headers["Set-Cookie"].startswith("cf_cp_s=")
    return headers["Set-Cookie"].split(";", 1)[0]


@contextmanager
def serve(binary, config, port):
    runner = config.parent / "runner"
    runner.unlink(missing_ok=True)
    runner.symlink_to(binary)
    proc = subprocess.Popen([binary, "serve", "--config", config], cwd=config.parent,
                            stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True)
    try:
        for _ in range(150):
            if proc.poll() is not None:
                raise RuntimeError("server failed to start: " + proc.stderr.read()[-600:])
            try:
                request(port, API + "/bootstrap", status=401)
                break
            except ConnectionRefusedError:
                time.sleep(0.03)
        else:
            raise RuntimeError("server did not start")
        yield proc
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=8)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
            raise
        proc.stderr.close()
    assert proc.returncode == 0, f"abnormal shutdown {proc.returncode}"


def seed(db, job_id):
    stamp = "2026-10-29T12:00:00Z"
    job = {"id": job_id, "type": "llm.request", "status": "running", "createdAt": stamp,
           "workspaceId": "demo", "siteId": "blog", "result": {"notes": ["sample"]},
           "events": [{"id": i, "time": stamp, "stream": "stderr", "text": "a\nb", "code": "example"}
                      for i in (1, 2)]}
    with closing(sqlite3.connect(db)) as conn:
        conn.execute("INSERT INTO jobs VALUES(?,?,?,?,?,?)",
                     (job_id, "blog", job["type"], job["status"], json.dumps(job), 1))
        conn.commit()


def fetch(port, cookie, route):
    body, headers = request(port, API + route, cookie)
    assert headers["Cache-Control"] == "no-store"
    return json.loads(body)["data"]


def check_job(port, cookie, job_id):
    path = "/jobs/" + job_id
    job = fetch(port, cookie, path)
    assert job["status"] == "failed" and job["error"]["code"] == "internal" and job["completedAt"]
    assert job["events"][1]["stream"] == "stderr" and job["result"]["notes"] == ["sample"]
    body, headers = request(port, API + path + "/events?after=0", cookie, {"Last-Event-ID": "1"})
    assert headers["Content-Type"].startswith("text/event-stream")
    assert body.startswith(b"id: 2\nevent: job\ndata: ") and body.count(b"\n\n") == 1
    assert json.loads(body.split(b"data: ", 1)[1]) == job["events"][1]
    return job


def comparable(port, cookie):
    values = {}
    for route in ["/onboarding", "/workspaces", WS, SITE, SITE + "/dev", SITE + "/components",
                  SITE + "/components/hero/source", SITE + "/components/hero/usage", SITE + "/components/trash",
                  "/services", "/services/kangu.service/logs?lines=2", WS + "/repos",
                  WS + "/repos/apps%2Fblog/status", WS + "/repos/apps%2Fblog/diff?path=New+file.txt"]:
        data = fetch(port, cookie, route)
        if route == "/onboarding":
            assert data.pop("updatedAt")
        if route == "/workspaces":
            assert data[0].pop("createdAt") and data[0].pop("lastOpenedAt")
        values[route] = data
    return values


def check_runner(rust, go, root):
    """Compare argv and stdin byte for byte without launching a provider."""
    fake = root / "echo-codex"
    fake.write_text('#!/bin/sh\nprintf "%s\\n" "$@"\ncat\n')
    fake.chmod(0o700)
    for spec in ({"kind": "component", "model": "fixture", "reasoningEffort": "high"},
                 {"kind": "request"}, {"threadId": "thread-fixture"}):
        body = {"jobId": "fixture", "prompt": "  A new card.  ", **spec}
        (root / "blog.json").write_text(json.dumps(body))
        args = ["agent-runner", "--app", "blog", "--workspace", root / "ws",
                "--spec-dir", root, "--codex", fake]
        assert subprocess.check_output([rust, *args]) == subprocess.check_output([go, *args]), spec
    print("Agent argv, component and request prompts, and resume matched")


def mutate(port, cookie, route, payload, key="", *, method="POST"):
    with closing(HTTPConnection("127.0.0.1", port, timeout=8)) as client:
        headers = {"Cookie": cookie, "Content-Type": "application/json", "Origin": f"http://127.0.0.1:{port}"}
        if key:
            headers["Idempotency-Key"] = key
        client.request(method, API + SITE + route, json.dumps(payload), headers=headers)
        response = client.getresponse()
        answer = json.loads(response.read())
        assert response.status == 202, (route, response.status, answer.get("error"))
        return answer["data"]


def completed(port, cookie, job):
    for _ in range(150):
        current = fetch(port, cookie, "/jobs/" + job["id"])
        if current["status"] == "succeeded":
            return current
        assert current["status"] in ("queued", "running"), current.get("error")
        time.sleep(0.1)
    raise AssertionError("Timed out waiting for job")


def check_site_jobs(rust, go, root):
    config, port = setup(root)
    component = root / "ws/apps/blog/app/components/content/Hero.vue"
    original = component.read_bytes()
    trashed = None
    pending = None
    for index, binary in enumerate((rust, go, rust)):
        login = link(binary, config)
        with serve(binary, config, port):
            cookie = exchange(port, login)
            mutate(port, cookie, "/dev/start", {})
            try:
                for _ in range(120):
                    if fetch(port, cookie, SITE + "/dev")["status"] == "ready":
                        break
                    time.sleep(0.1)
                assert fetch(port, cookie, SITE + "/pages")["pages"][0]["path"] == "/"
                if trashed:
                    entries = fetch(port, cookie, SITE + "/components/trash")
                    assert trashed in entries and not component.exists(), (trashed, entries)
                    route = f"/components/trash/{trashed['trashId']}/restore"
                    restored = completed(port, cookie, mutate(port, cookie, route, {}))
                    assert restored["result"]["componentId"] == "hero"
                    assert component.read_bytes() == original
                if pending:
                    history = fetch(port, cookie, SITE + "/requests")["requests"]
                    assert any(row["id"] == pending and row["proposal"] == "pending" for row in history)
                    route = f"/requests/{pending}/apply"
                    applied = completed(port, cookie, mutate(port, cookie, route, {}))
                    assert applied["result"]["applied"][0]["path"] == "/"
                    assert mutate(port, cookie, route, {})["id"] == applied["id"]
                    assert (root / f"state/requests/{pending}.applied.json").is_file()
                if index < 2:
                    job = completed(port, cookie, mutate(port, cookie, "/requests",
                                    {"prompt": "Change home", "currentPath": "/"}, f"run-{index}"))
                    assert job["result"]["applyState"] == "pending" and "Updated body" not in json.dumps(job)
                    assert not (root / "ws/apps/blog/.couchfusion/request").exists()
                    pending = job["id"]
                    image = "data:image/png;base64,iVBORw0KGgo="
                    shot = completed(port, cookie, mutate(port, cookie, "/requests",
                                     {"prompt": "Check layout", "screenshot": image}, f"shot-{index}"))
                    assert shot["result"]["summary"] == "Layout checked." and image not in json.dumps(shot)
                    assert shot["result"]["usage"]["inputTokens"] == 21
                    usage = fetch(port, cookie, SITE + "/components/hero/usage")
                    removed = completed(port, cookie, mutate(port, cookie, "/components/hero",
                                        {"expectedSha256": usage["sha256"], "acknowledgeUsage": True},
                                        method="DELETE"))
                    entries = fetch(port, cookie, SITE + "/components/trash")
                    trashed = next(item for item in entries if item["trashId"] == removed["id"])
                    assert trashed["restorable"] and not component.exists()
            finally:
                mutate(port, cookie, "/dev/stop", {})
    print("PASS  reviewed page proposals in both directions and ephemeral image turns")
    print("PASS  component deletion and byte-identical restore in both directions")


def run(rust, go, root):
    config, port = setup(root)
    check_runner(rust, go, root)
    db = root / "state/control.db"
    rust_link = link(rust, config)
    go_link = link(go, config)
    seed(db, "first")
    with serve(rust, config, port):
        rust_cookie = exchange(port, go_link)
        first = check_job(port, rust_cookie, "first")
        reference = comparable(port, rust_cookie)
        capabilities = set(fetch(port, rust_cookie, "/bootstrap")["capabilities"])
    seed(db, "second")
    for binary in (rust, go):
        subprocess.run([binary, "doctor", "--config", config], check=True, stdout=subprocess.DEVNULL)
        with closing(sqlite3.connect(db)) as conn:
            assert conn.execute("SELECT status FROM jobs WHERE id='second'").fetchone()[0] == "running"
    print("PASS  both doctor commands left the running job intact")
    with serve(go, config, port):
        go_cookie = exchange(port, rust_link)
        assert fetch(port, rust_cookie, "/bootstrap")["mode"] == "managed"
        assert set(fetch(port, rust_cookie, "/bootstrap")["capabilities"]) == capabilities
        print("PASS  both login-link directions and Rust session on Go", flush=True)
        assert check_job(port, go_cookie, "first") == first
        second = check_job(port, go_cookie, "second")
        candidate = comparable(port, go_cookie)
        for route, expected in reference.items():
            assert candidate[route] == expected, f"response mismatch for {route}: {candidate[route]} vs {expected}"
        print("PASS  managed API and replay of Rust jobs on Go", flush=True)
        deploy = completed(port, go_cookie, mutate(port, go_cookie, "/prod/deploy", {"confirm": "blog"}))
        live = fetch(port, go_cookie, SITE + "/prod")
        assert live["current"] == deploy["result"]["release"] and live["releases"][0]["appDirty"]
        assert "diskFreeGib" in live["admission"]
    with serve(rust, config, port):
        request(port, go_link, status=401)
        request(port, rust_link, status=401)
        assert check_job(port, go_cookie, "second") == second
        assert comparable(port, go_cookie) == reference
        restored = fetch(port, go_cookie, SITE + "/prod")
        assert restored["current"] == live["current"] and restored["releases"] == live["releases"]
        assert restored["dev"] == live["dev"]
        assert fetch(port, go_cookie, "/jobs/" + deploy["id"]) == deploy
        print("PASS  Rust read the Go release, workspace comparison and deployment job")
    with closing(sqlite3.connect(db)) as conn:
        assert conn.execute("PRAGMA integrity_check").fetchone()[0] == "ok"
    print("PASS  Rust rollback with Go session and recovered job")
    check_site_jobs(rust, go, root / "site-jobs")


if __name__ == "__main__":
    if len(sys.argv) != 3 or not __debug__:
        sys.exit("Usage: python3 interop.py RUST_SERVER GO_SERVER  (assertions must be enabled)")
    with TemporaryDirectory(prefix="cf-interop-") as work:
        run(Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve(), Path(work))
