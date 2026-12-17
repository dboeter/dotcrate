#!/usr/bin/env python3
"""Tests run_one.py against a fake `claude`; no model, no login, no network."""
import json, os, stat, subprocess, sys, tempfile, unittest, warnings
warnings.simplefilter("ignore", ResourceWarning)
HERE = os.path.dirname(os.path.abspath(__file__))
FAKE = r'''#!PY
import json, os, sys, threading, queue
turns = json.load(open(os.path.join(os.getcwd(), "script.json"))); q = queue.Queue(); log = open(os.path.join(os.getcwd(), "said.jsonl"), "a")
def rd():
    for l in sys.stdin: log.write(l); log.flush(); q.put(json.loads(l))
    q.put(None)
threading.Thread(target=rd, daemon=True).start()
def out(o): print(json.dumps(o), flush=True)
def ev(e): out({"type": "stream_event", "event": e})
def interrupted():
    try: m = q.get(timeout=0.15)
    except queue.Empty: return False
    return bool(m) and m["type"] == "control_request"
U = {"input_tokens": 1, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0}
out({"type": "system", "subtype": "init", "model": "fake"})
for turn in turns:
    if q.get() is None: break
    cut = False
    for resp in turn:
        ev({"type": "message_start", "message": {"model": "fake", "usage": U}})
        for b in resp:
            if isinstance(b, int):
                ev({"type": "content_block_start", "content_block": {"type": "text"}})
                ev({"type": "content_block_delta", "delta": {"type": "text_delta", "text": "x" * b}})
            else:
                ev({"type": "content_block_start", "content_block": {"type": "tool_use", "name": b[0]}})
                ev({"type": "content_block_delta", "delta": {"type": "input_json_delta", "partial_json": json.dumps({("skill" if b[0] == "Skill" else "file_path"): b[1]})}})
            ev({"type": "content_block_stop"})
        ev({"type": "message_delta", "delta": {"stop_reason": "tool_use" if isinstance(resp[-1], list) else "end_turn"}, "usage": {}})
        if interrupted(): cut = True; break
    out({"type": "result", "subtype": "error_during_execution" if cut else "success", "is_error": False, "total_cost_usd": 0})
    if cut: break
'''
S = lambda n: ["Skill", n]; R = lambda p: ["Read", p]
LOOK = [R("/p/src/a.py")]

class Runs(unittest.TestCase):
    def go(self, needs, turns):
        with tempfile.TemporaryDirectory() as d:
            c = os.path.join(d, "claude"); open(c, "w").write(FAKE.replace("PY", sys.executable, 1)); os.chmod(c, stat.S_IRWXU)
            json.dump(turns, open(os.path.join(d, "script.json"), "w")); open(os.path.join(d, "p.txt"), "w").write("task")
            subprocess.run([sys.executable, HERE + "/run_one.py", "--project", d, "--prompt-file", d + "/p.txt", "--out", d + "/o.json",
                            "--needs", json.dumps(needs), "--timeout", "20"], check=True, env={**os.environ, "PATH": d + ":" + os.environ["PATH"]})
            r = json.load(open(d + "/o.json")); r["said"] = [json.loads(l) for l in open(d + "/said.jsonl")]
            return r["stopped"], len(r["responses"]), r["follow_up_after"], r

    def test_one_need_stops_after_the_choice(self):
        self.assertEqual(self.go([["a"]], [[[S("a")], LOOK, LOOK, [900]]])[:3], ("choice-visible", 2, None))
    def test_second_step_is_reached(self):
        self.assertEqual(self.go([["a"], ["b"]], [[[S("a")], LOOK, [900, R("/p/x")], [S("b")], LOOK, LOOK]])[:3], ("choice-visible", 5, None))
    def test_follow_up_once_then_second_need(self):
        s, n, f, r = self.go([["a"], ["b"]], [[[S("a")], [900]], [[S("b")], LOOK, LOOK]])
        self.assertEqual((s, n, f), ("choice-visible", 4, 2)); self.assertEqual(sum(m["type"] == "user" for m in r["said"]), 2)
    def test_no_second_follow_up(self):
        self.assertEqual(self.go([["a"], ["b"]], [[[S("a")], [9]], [[900]], [[S("b")]]])[:3], (None, 3, 2))
    def test_no_follow_up_for_a_missed_single_need(self):
        self.assertEqual(self.go([["a"]], [[[S("z")], [900]], [[S("a")]]])[:3], (None, 2, None))
    def test_no_need_stops_at_the_answer(self):
        self.assertEqual(self.go([], [[LOOK, [900], LOOK]])[:3], ("text-cap", 2, None))
    def test_response_limit(self):
        self.assertEqual(self.go([["a"]], [[LOOK] * 20])[:3], ("max-responses", 12, None))
    def test_router_reads_count(self):
        turn = [[S("router")], [R("/p/.claude/skills/router/catalog/x.md")], [R("/lib/skills/a/SKILL.md")], LOOK, [R("/p/.claude/skills/router/catalog/y.md")], [R("/lib/skills/b/SKILL.md")], LOOK, LOOK]
        self.assertEqual(self.go([["a"], ["b"]], [turn])[:3], ("choice-visible", 7, None))

if __name__ == "__main__":
    unittest.main(warnings="ignore")
