#!/usr/bin/env python3
"""Run one Claude Code session on one task and record which skills it loads.

  run_one.py --project DIR --prompt-file FILE --out FILE.json [--needs JSON] [--model M] [--effort E] [--keep-session]

The session has the tools Skill, Read, Glob and Grep only, so it can change
nothing. --needs is the task's "expected" list: each inner list is one need,
any skill in it meets that need. class Rule decides when the session ends."""
import argparse, json, os, re, subprocess, sys, threading, time

FOLLOW_UP = "Fine. Go on with the rest of my request."

def skill_of(call):
    """The skill a tool call loads, or None. A router loads by reading a SKILL.md."""
    i = call.get("input") or {}
    if call["tool"] == "Skill": return i.get("skill", "?")
    m = re.search(r"/([^/]+)/SKILL\.md$", str(i.get("file_path", ""))) if call["tool"] == "Read" else None
    return m.group(1) if m else None

def is_load(call):
    return skill_of(call) is not None or (call["tool"] == "Read" and "/.claude/skills/" in str((call.get("input") or {}).get("file_path", "")))

class Rule:
    """When to stop. It looks at the needs of the task, never at the task's class or the setup.

    - Every need met (or the task has none): stop at the end of the first
      response after a load that loads nothing more, or when the answer is
      being written (a text block over text_cap characters).
    - A need still open: do not stop. The model ends its turn itself, or
      max_responses ends the session.
    - The model ends its turn with some needs met and others open: send
      FOLLOW_UP, once. A task with one need can never get it."""
    def __init__(self, needs, text_cap=600, max_responses=12):
        self.needs, self.text_cap, self.max_responses, self.followed_up = needs, text_cap, max_responses, False
    def met(self, calls):
        got = {skill_of(c) for c in calls}
        return [bool(got & set(n)) for n in self.needs]
    def on_text(self, length, calls):
        return "text-cap" if length > self.text_cap and all(self.met(calls)) else None
    def on_response(self, n, stop_reason, calls):
        if stop_reason != "tool_use": return None
        loads = [c["response"] for c in calls if is_load(c)]
        if all(self.met(calls)) and loads and n not in loads: return "choice-visible"
        return "max-responses" if n >= self.max_responses else None
    def on_turn_end(self, n, calls):
        met = self.met(calls)
        if self.followed_up or not any(met) or all(met) or n >= self.max_responses: return None
        self.followed_up = True
        return FOLLOW_UP

SETTINGS = {"disableBundledSkills": True, "disableClaudeAiConnectors": True, "syncClaudeAiSkills": False,
            "syncClaudeAiPlugins": False, "enabledPlugins": {}, "disableAllHooks": True, "autoMemoryEnabled": False,
            "disableSkillShellExecution": True, "includeGitInstructions": False}
TOOLS = "Skill,Read,Glob,Grep"

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--project", required=True)
    ap.add_argument("--prompt-file", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--needs", default="[]")
    ap.add_argument("--model", default="claude-opus-5-5")
    ap.add_argument("--effort", default="medium")
    ap.add_argument("--timeout", type=int, default=400)
    ap.add_argument("--keep-session", action="store_true")
    a = ap.parse_args()
    rule = Rule(json.loads(a.needs))
    env = {k: os.environ[k] for k in ("HOME", "PATH", "USER", "LANG", "CLAUDE_CONFIG_DIR") if k in os.environ}
    env.update(DISABLE_AUTOUPDATER="1", CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="1", CLAUDE_CODE_DISABLE_AUTO_MEMORY="1")
    cmd = ["claude", "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
           "--include-partial-messages", "--model", a.model, "--effort", a.effort, "--max-turns", str(rule.max_responses),
           "--setting-sources", "project", "--settings", json.dumps(SETTINGS), "--strict-mcp-config",
           "--tools", TOOLS, "--allowedTools", TOOLS, "--permission-mode", "dontAsk"]
    if not a.keep_session:
        cmd.append("--no-session-persistence")
    t0 = time.time(); now = lambda: round(time.time() - t0, 2)
    p = subprocess.Popen(cmd, cwd=a.project, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    r = {"model_asked": a.model, "effort": a.effort, "needs": rule.needs, "init": None, "responses": [], "calls": [],
         "stopped": None, "follow_up_after": None, "results": [], "result": None}
    def send(o): p.stdin.write(json.dumps(o) + "\n"); p.stdin.flush()
    def say(text): send({"type": "user", "message": {"role": "user", "content": text}})
    def stop(why):
        if why and not r["stopped"]:
            r["stopped"] = why
            send({"type": "control_request", "request_id": "stop", "request": {"subtype": "interrupt"}})
    say(open(a.prompt_file, encoding="utf-8").read().strip())
    killer = threading.Timer(a.timeout, p.kill); killer.start()
    err = []
    reader = threading.Thread(target=lambda: err.append(p.stderr.read()), daemon=True); reader.start()
    cur = None; textlen = 0; tool = None; text = []
    for line in p.stdout:
        try: e = json.loads(line)
        except ValueError: continue
        t = e.get("type")
        if t == "system" and e.get("subtype") == "init" and not r["init"]:
            r["init"] = {k: e.get(k) for k in ("model", "claude_code_version", "tools", "skills", "agents", "plugins", "mcp_servers", "permissionMode")}
        elif t == "stream_event":
            ev = e["event"]; et = ev["type"]
            if et == "message_start":
                cur = {"model": ev["message"].get("model"), "usage": ev["message"]["usage"], "at": now()}
                r["responses"].append(cur)
            elif et == "content_block_start":
                textlen = 0; b = ev["content_block"]
                tool = {"tool": b["name"], "json": "", "response": len(r["responses"]), "at": now()} if b["type"] == "tool_use" else None
            elif et == "content_block_delta":
                d = ev["delta"]
                if d["type"] == "text_delta":
                    textlen += len(d["text"]); text.append(d["text"]); stop(rule.on_text(textlen, r["calls"]))
                elif d["type"] == "input_json_delta" and tool is not None: tool["json"] += d["partial_json"]
            elif et == "content_block_stop" and tool:
                try: tool["input"] = json.loads(tool.pop("json") or "{}")
                except ValueError: pass
                r["calls"].append(tool); tool = None
            elif et == "message_delta" and cur is not None:
                cur["usage_end"] = ev.get("usage"); cur["stop_reason"] = ev["delta"].get("stop_reason")
                stop(rule.on_response(len(r["responses"]), cur["stop_reason"], r["calls"]))
        elif t == "result":
            res = {k: e.get(k) for k in ("subtype", "is_error", "num_turns", "duration_ms", "duration_api_ms", "total_cost_usd", "usage", "modelUsage", "permission_denials", "errors", "session_id")}
            if e.get("is_error"): res["text"] = str(e.get("result"))[:500]
            r["results"].append(res); r["result"] = res
            go_on = None if e.get("is_error") or r["stopped"] or e.get("subtype") != "success" else rule.on_turn_end(len(r["responses"]), r["calls"])
            if go_on:
                r["follow_up_after"] = len(r["responses"]); text.append("\n\n[follow-up sent]\n\n"); say(go_on)
            else:
                p.stdin.close(); break
    p.wait(); killer.cancel(); reader.join(5)
    r["text"] = "".join(text)[:8000]; r["wall_s"] = now(); r["exit"] = p.returncode; r["stderr"] = "".join(err)[-1000:]
    if r["result"] is None and r["stopped"] is None: r["stopped"] = "timeout-or-crash"
    json.dump(r, open(a.out, "w"), indent=1)

if __name__ == "__main__":
    main()
