"""Compare a release launcher with the pre-switch binary on Linux or macOS."""

import argparse
import contextlib
import http.cookiejar
import json
import os
from pathlib import Path
import pty
import re
import select
import signal
import socket
import subprocess
import tempfile
import time
import urllib.request


@contextlib.contextmanager
def process(command, home, env, redirected=()):
    master, slave = pty.openpty()
    child = None
    try:
        streams = {stream: subprocess.PIPE if stream in redirected else slave
                   for stream in ("stdin", "stdout", "stderr")}
        child = subprocess.Popen(command, env=env, cwd=home, **streams)
        if child.stdin:
            child.stdin.close()
        yield child, master
    finally:
        if child is not None:
            if child.poll() is None:
                child.kill()
            child.wait()
            for stream in (child.stdout, child.stderr):
                if stream:
                    stream.close()
        os.close(slave)
        os.close(master)


def read_until(fd, pattern):
    data = b""
    until = time.monotonic() + 12
    while not (match := re.search(pattern, data)):
        if not select.select([fd], [], [], max(0, until - time.monotonic()))[0]:
            raise RuntimeError("Timed out waiting for launcher output")
        chunk = os.read(fd, 4096)
        if not chunk:
            raise RuntimeError("Launcher closed its output prematurely")
        data += chunk
    return match


@contextlib.contextmanager
def activity_stream(home, origin, session):
    """Keep the loopback subscription open until the launcher has exited."""
    root = home / "stream workspace"
    site = root / "apps" / "studio"
    site.mkdir(parents=True)
    (root / "layers").mkdir()
    (site / "package.json").write_text('{"scripts":{"dev":"nuxt dev"}}\n')
    (site / "nuxt.config.ts").write_text("export default defineNuxtConfig({})\n")
    tool = home / "bun"
    tool.write_text('#!/bin/sh\n[ "$*" = "run dev" ] || exit 1\nexec /bin/sleep 45\n')
    tool.chmod(0o700)

    def post(path, body):
        req = urllib.request.Request(origin + "/api/v1/" + path, json.dumps(body).encode(),
                                     {"Content-Type": "application/json", "Origin": origin})
        with session.open(req, timeout=5) as response:
            return json.load(response)["data"]

    wid = post("workspaces/register", {"root": str(root), "name": "Stream"})["id"]
    dev = post(f"workspaces/{wid}/sites/studio/processes/script:dev/start", {})
    pid = dev["pid"]
    assert pid > 1 and dev["status"] == "running"
    try:
        url = origin + "/api/v1/processes/" + dev["id"] + "/events"
        with session.open(url, timeout=5) as stream:
            assert stream.headers.get_content_type() == "text/event-stream"
            assert stream.readline().startswith(b"id: ")
            os.kill(pid, 0)
            yield
    finally:
        try:
            os.kill(pid, 0)
        except ProcessLookupError:
            pass
        else:
            os.kill(pid, signal.SIGKILL)
            raise AssertionError("Launcher left a managed child running")


def check_ui(binary, home, env, stopping_signal, *, manual=False):
    opener = home / "opened"
    opener.unlink(missing_ok=True)
    args = [binary, "ui", "--no-open"] if manual else [binary]
    redirect = ("stdin", "stdout", "stderr") if manual else ()
    with process(args, home, env, redirect) as (child, master):
        fd = child.stdout.fileno() if manual else master
        pattern = rb"CouchFusion UI: ((http://127\.0\.0\.1:(\d+))/\?token=\S+)\r?\n"
        if not manual:
            pattern += rb"Could not open a browser: .+\r?\nOpen \1 manually\."
        match = read_until(fd, pattern)
        url, origin, port = (value.decode() for value in match.groups())
        # The fake desktop helper fails after it starts. The printed link must work.
        if not manual:
            assert opener.read_text().splitlines() == [url]
        session = urllib.request.build_opener(
            urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        with session.open(url, timeout=5) as response:
            assert response.status == 200 and b"<html" in response.read().lower()
        with session.open(origin + "/api/v1/bootstrap", timeout=5) as response:
            assert json.load(response)["data"]
        stream = activity_stream(home, origin, session) if manual else contextlib.nullcontext()
        with stream:
            child.send_signal(stopping_signal)
            assert child.wait(timeout=15) == 0, "Launcher failed to stop cleanly"
        if manual:
            assert not opener.exists()
        with socket.socket() as sock:
            assert sock.connect_ex(("127.0.0.1", int(port))) != 0, "UI listener still active"


def check_automation(old, new, home, env):
    def run(binary, args):
        result = subprocess.run([binary, *args], env=env, cwd=home,
                                input=b"", capture_output=True, timeout=8)
        return result.returncode, result.stdout, result.stderr

    versions = {}
    verbs = ("init", "new", "create_layer")
    for binary in (old, new):
        code, stdout, stderr = run(binary, ["--version"])
        assert code == 0 and not stderr and stdout.strip()
        versions[binary] = stdout.strip()
        for alias in ("version", "-v"):
            assert run(binary, [alias]) == (0, stdout, b"")
    for args in ([], ["unknown"], ["ui", "stray"], ["ui", "--port", "-1"],
                 ["ui", "--port", "65536"], *([v, "--bad-flag"] for v in verbs)):
        results = []
        for binary in (old, new):
            code, out, err = run(binary, args)
            assert code == 2 and b"deprecated" not in err
            results.append([re.sub(rb"\d{4}/\d\d/\d\d \d\d:\d\d:\d\d", b"TIME",
                                   stream.replace(versions[binary], b"VERSION"))
                            for stream in (out, err)])
        assert results[0] == results[1], f"CLI output changed for {args}"
    for stream in ("stdin", "stdout", "stderr"):
        with process([new], home, env, (stream,)) as (child, _):
            assert child.wait(timeout=5) == 2, f"UI started with redirected {stream}"
    for verb in verbs:
        with process([new, verb, "--bad-flag"], home, env) as (child, master):
            assert child.wait(timeout=5) == 2
            read_until(master, b"Terminal setup with " + verb.encode() + b" is deprecated")
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        sock.listen()
        code, _, err = run(new, ["ui", "--port", str(sock.getsockname()[1])])
        assert code == 1 and b"start UI listener" in err
    assert not (home / "opened").exists()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    args = parser.parse_args()
    binary = args.candidate.resolve()
    with tempfile.TemporaryDirectory(prefix="cf-launch-") as directory:
        home = Path(directory)
        env = {"HOME": directory, "PATH": directory + os.pathsep + os.environ["PATH"],
               "GIT_CONFIG_NOSYSTEM": "1", "GIT_ALLOW_PROTOCOL": "file"}
        for name in ("open", "xdg-open"):
            helper = home / name
            helper.write_text('#!/bin/sh\nprintf "%s\\n" "$1" >> "$HOME/opened"\nexit 7\n')
            helper.chmod(0o700)
        check_automation(args.baseline.resolve(), binary, home, env)
        check_ui(binary, home, env, signal.SIGINT)
        check_ui(binary, home, env, signal.SIGTERM)
        check_ui(binary, home, env, signal.SIGTERM, manual=True)
    print("PASS CLI output, terminal detection, browser failure, loopback session, signals, live stream and child shutdown")


if __name__ == "__main__":
    main()
