#!/usr/bin/env python3
"""Exercise the generated workbench on an isolated managed server with Playwright."""
from pathlib import Path
from tempfile import TemporaryDirectory
import os
import shutil
import subprocess
import sys

from interop import link, serve, setup


def run(binary, web, root):
    public = web / ".output/public"
    if not (public / "index.html").is_file():
        sys.exit("Generate the SPA first with bun run generate in web/")
    config, port = setup(root)
    shutil.copytree(public, root / "spa", dirs_exist_ok=True)
    env = dict(os.environ, CF_TEST_ORIGIN=f"http://127.0.0.1:{port}", CF_TEST_LINK=link(binary, config))
    with serve(binary, config, port):
        subprocess.run(["bun", "x", "playwright", "test", "--config", "playwright.managed.config.ts"],
                       cwd=web, env=env, check=True, timeout=100)


if __name__ == "__main__":
    if len(sys.argv) not in (2, 3):
        sys.exit("Usage: python3 -B workbench.py /path/to/couchfusion-server [web-directory]")
    web = Path(sys.argv[2]).resolve() if len(sys.argv) == 3 else Path(__file__).resolve().parents[3] / "web"
    with TemporaryDirectory(prefix="cf-ui-") as work:
        run(Path(sys.argv[1]).resolve(), web, Path(work))
