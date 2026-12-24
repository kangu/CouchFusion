"""Verify the explicit-UI fallback after reverting the web-first launch change."""

import os
from pathlib import Path
import pty
import select
import subprocess
import sys
import tempfile


def check(binary):
    with tempfile.TemporaryDirectory(prefix="cf-explicit-ui-") as home:
        env = {"HOME": home, "PATH": home, "GIT_CONFIG_NOSYSTEM": "1"}
        # A caller capturing output and one using a real terminal must both
        # get the original usage error. install.mjs separately starts the UI.
        piped = subprocess.run([binary], cwd=home, env=env, input=b"", capture_output=True, timeout=5)
        assert piped.returncode == 2 and b"command required" in piped.stderr
        master, slave = pty.openpty()
        try:
            with subprocess.Popen([binary], cwd=home, env=env, stdin=slave, stdout=slave, stderr=slave) as child:
                try:
                    assert child.wait(timeout=5) == 2
                except subprocess.TimeoutExpired:
                    child.kill()
                    raise AssertionError("Bare terminal launch started a server in rollback mode") from None
            assert select.select([master], [], [], 2)[0]
            assert b"command required" in os.read(master, 4096)
        finally:
            os.close(slave)
            os.close(master)


if __name__ == "__main__":
    baseline, candidate = sys.argv[1:]
    check(Path(baseline).resolve())
    check(Path(candidate).resolve())
    print("PASS both fallback launchers require an explicit command on a terminal and in a pipe")
