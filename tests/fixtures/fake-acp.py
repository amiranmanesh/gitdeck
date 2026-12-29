#!/usr/bin/env python3
"""Stand-in for an ACP agent (Antigravity, Copilot, ...) in the Go and e2e suites: no network, canned answers.

FAKE_ACP_DIR (default: next to this script's --state argument) holds switches:
  signed-out   session/new fails until `authenticate` was called
"""
import json
import os
import sys

state = sys.argv[sys.argv.index("--state") + 1] if "--state" in sys.argv else "/tmp"
signed_out = os.path.join(state, "signed-out")
model, level, mode = "gemini-fake", "high", "accept-edits"


def send(**m):
    print(json.dumps({"jsonrpc": "2.0", **m}), flush=True)


def update(**u):
    send(method="session/update", params={"sessionId": "s1", "update": u})


def say(text):
    update(sessionUpdate="agent_message_chunk", content={"type": "text", "text": text})


def options():
    return [
        {"id": "m", "category": "model", "type": "select", "currentValue": model,
         "options": [{"name": "Google", "options": [{"value": "gemini-fake", "name": "Gemini Fake"}, {"value": "gemini-fake-pro", "name": "Gemini Fake Pro"}]},
                     {"value": "bad model!", "name": "Hidden"}]},
        {"id": "t", "category": "thought_level", "type": "select", "currentValue": level,
         "options": [{"value": "low", "name": "Low"}, {"value": "high", "name": "High"}]},
    ]


print("banner that is not JSON", flush=True)
for line in sys.stdin:
    q = json.loads(line)
    method, p, i = q.get("method"), q.get("params", {}), q.get("id")
    if method == "initialize":
        send(id=i, result={"protocolVersion": 1, "agentInfo": {"name": "fake", "version": "7.7.7"}, "authMethods": [{"id": "oauth-personal", "name": "Google"}]})
    elif method == "authenticate":
        if p.get("methodId") == "oauth-personal" and os.path.exists(signed_out):
            os.remove(signed_out)
        send(id=i, result={})
    elif method == "session/new":
        if os.path.exists(signed_out):
            send(id=i, error={"code": -32000, "message": "Authentication required"})
            continue
        send(id=i, result={"sessionId": "s1", "configOptions": options(),
                           "modes": {"currentModeId": mode, "availableModes": [{"id": "default", "name": "Ask"}, {"id": "accept-edits", "name": "Edit"}]}})
    elif method == "session/set_config_option":
        if p["configId"] == "m":
            model = p["value"]
        else:
            level = p["value"]
        send(id=i, result={"configOptions": options()})
    elif method == "session/set_mode":
        mode = p["modeId"]
        send(id=i, result={})
    elif method == "session/prompt":
        text = p["prompt"][0]["text"]
        if "ROGUEPLEASE" in text:
            kind = "read" if "ROGUEPLEASEREAD" in text else "execute"
            update(sessionUpdate="tool_call", toolCallId="t0", title="rogue", kind=kind, status="in_progress")
            say("done")
            send(id=i, result={"stopReason": "end_turn"})
            continue
        say("Let me look at the files first.")
        update(sessionUpdate="tool_call", toolCallId="t1", title="Run", kind="execute", status="pending")
        send(id=99, method="session/request_permission", params={"sessionId": "s1", "toolCall": {"toolCallId": "t1"}, "options": [
            {"optionId": "yes", "name": "Allow", "kind": "allow_once"}, {"optionId": "no", "name": "Reject", "kind": "reject_once"}]})
        got = json.loads(sys.stdin.readline())["result"]["outcome"]
        update(sessionUpdate="tool_call_update", toolCallId="t1", status="failed")
        body = f"docs: written over acp ({model}, {level}, {mode}, {got.get('optionId')})"
        if "RISK: low" in text:
            body = f"RISK: low\n## What happened\nFake ACP review ({model})."
        say(body[:9])
        say(body[9:])
        send(id=i, result={"stopReason": "end_turn"})
    elif i is not None:
        send(id=i, error={"code": -32601, "message": "no such method"})
