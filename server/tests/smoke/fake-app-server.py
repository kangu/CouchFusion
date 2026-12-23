#!/usr/bin/env python3
"""Minimal Codex image-turn fixture. Never contact an external service."""
import json
import sys
from pathlib import Path


def send(**message):
    print(json.dumps(message), flush=True)


def read(method):
    message = json.loads(input())
    assert message["method"] == method
    return message


assert sys.argv[1] == "app-server"
assert "sandbox_workspace_write.network_access=false" in sys.argv
assert "notify=[]" in sys.argv
send(id=read("initialize")["id"], result={})
read("initialized")
thread = read("thread/start")
assert thread["params"]["ephemeral"]
assert thread["params"]["sandbox"] == "workspace-write"
assert thread["params"]["approvalPolicy"] == "never"
assert Path(thread["params"]["cwd"]).resolve() == Path.cwd().resolve()
send(id=thread["id"], result={"thread": {"id": "ephemeral-1"}})
turn = read("turn/start")
assert turn["params"]["threadId"] == "ephemeral-1"
text, image = turn["params"]["input"]
assert text["type"] == "text" and ".couchfusion/request/" in text["text"]
assert image == {"type": "image", "url": "data:image/png;base64,iVBORw0KGgo="}
send(id=turn["id"], result={"turn": {"id": "turn-1"}})
send(method="turn/started", params={})
send(method="item/completed", params={"item": {"type": "userMessage", "content": [image]}})
send(method="item/completed", params={"item": {"type": "reasoning", "text": "never relay"}})
send(id=19, method="item/commandExecution/requestApproval", params={})
denied = json.loads(input())
assert denied["id"] == 19 and denied["error"]["code"] == -32601
send(method="item/completed", params={"item": {"type": "agentMessage", "text": "Layout checked."}})
send(method="thread/tokenUsage/updated", params={
    "tokenUsage": {"total": {"inputTokens": 21, "cachedInputTokens": 4, "outputTokens": 7}}})
send(method="turn/completed", params={"turn": {"status": "completed"}})
