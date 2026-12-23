#!/usr/bin/env python3
"""Exercise the Linux controller's 256 MiB budget with concurrent maximum-size image submissions."""
from base64 import b64encode
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from http.client import HTTPConnection
from pathlib import Path
from tempfile import TemporaryDirectory
from threading import Barrier
import json
import sys

from interop import API, SITE, exchange, link, serve, setup


def run(binary, root):
    config, port = setup(root)
    png = b"\x89PNG\r\n\x1a\n" + bytes((10 << 20) - 8)
    image = "data:image/png;base64," + b64encode(png).decode()
    data = json.dumps({"prompt": "Check layout", "screenshot": image}).encode()
    ready = Barrier(6, timeout=10)
    login = link(binary, config)
    with serve(binary, config, port) as controller:
        cookie = exchange(port, login)

        def submit(index):
            headers = {"Cookie": cookie, "Content-Type": "application/json",
                       "Origin": f"http://127.0.0.1:{port}", "Idempotency-Key": f"example-{index}"}
            with closing(HTTPConnection("127.0.0.1", port, timeout=15)) as client:
                ready.wait()
                client.request("POST", API + SITE + "/requests", data, headers=headers)
                response = client.getresponse()
                # No dev server is running. Complete image validation, then
                # decline the request without ever starting a coding agent.
                assert response.status == 409, (response.status, response.read()[:180])
                assert json.loads(response.read())["error"]["code"] == "conflict"

        with ThreadPoolExecutor(max_workers=ready.parties) as workers:
            list(workers.map(submit, range(ready.parties)))
        status = Path(f"/proc/{controller.pid}/status").read_text()
        peak_kib = int(next(line.split()[1] for line in status.splitlines() if line.startswith("VmHWM:")))
        print(f"Peak controller RSS during {ready.parties} concurrent 10 MiB submissions: {peak_kib / 1024:.1f} MiB")
        assert peak_kib < 256 * 1024, "controller exceeded the packaged MemoryMax"


if __name__ == "__main__":
    if len(sys.argv) != 2 or not __debug__ or sys.platform != "linux":
        sys.exit("Usage on Linux: python3 -B memory.py GO_SERVER  (assertions must be enabled)")
    with TemporaryDirectory(prefix="cf-memory-") as work:
        run(Path(sys.argv[1]).resolve(), Path(work))
