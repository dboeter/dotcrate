#!/usr/bin/env python3
"""Run and score a skill selection trial.

  trial.py run     TASKS.json PROJECT RESULTS_DIR --repeats N [--ledger FILE] [--skip ID,ID | --only ID,ID] [--max-sessions N] [--max-usd X]
  trial.py score   TASKS.json RESULTS_DIR
  trial.py compare TASKS.json BASELINE_DIR ROUTER_DIR [--skip ID,ID]

TASKS.json: {"broad": [skill...], "tasks": [{"id", "class", "prompt",
"expected": [[skill, ...], ...], "companions": [skill...], "why"}]}. Each inner
list of "expected" is one need; any skill in it meets that need. An empty
"expected" means that the task needs no skill."""
import argparse, json, os, random, re, statistics as st, subprocess, sys, tempfile
from run_one import skill_of
HERE = os.path.dirname(os.path.abspath(__file__))
SEED = 263
ROUTER = "skill-router"

def ledger(path):
    rows = [json.loads(l) for l in open(path)] if os.path.exists(path) else []
    return len(rows), sum(x["usd"] or 0 for x in rows)

def failed(r):
    res = r["result"]
    return res is None or (res["is_error"] and r["stopped"] is None and res["subtype"] != "error_max_turns") or not r["responses"]

def chosen(a):
    skip, only = (set(filter(None, (getattr(a, k, "") or "").split(","))) for k in ("skip", "only"))
    return [t for t in json.load(open(a.tasks))["tasks"] if t["id"] not in skip and (not only or t["id"] in only)]

def run(a):
    tasks = chosen(a); os.makedirs(a.results, exist_ok=True)
    led = a.ledger
    for rep in range(1, a.repeats + 1):
        order = sorted(tasks, key=lambda t: t["id"]); random.Random(SEED + rep).shuffle(order)
        for t in order:
            out = os.path.join(a.results, f"{t['id']}-{rep}.json")
            if os.path.exists(out): continue
            for attempt in (1, 2):
                n, usd = ledger(led)
                if n >= a.max_sessions or usd >= a.max_usd: sys.exit(f"budget reached: {n} sessions, ${usd:.2f}")
                with tempfile.NamedTemporaryFile("w", suffix=".txt") as f:
                    f.write(t["prompt"]); f.flush()
                    subprocess.run([sys.executable, HERE + "/run_one.py", "--project", a.project, "--prompt-file", f.name, "--needs", json.dumps(t["expected"]), "--out", out + ".part"], check=True)
                r = json.load(open(out + ".part")); bad = failed(r)
                with open(led, "a") as f:
                    f.write(json.dumps({"what": f"{os.path.basename(a.results)}/{t['id']}-{rep}", "attempt": attempt, "usd": (r["result"] or {}).get("total_cost_usd"), "failed": bad}) + "\n")
                if not bad: os.rename(out + ".part", out); break
                os.rename(out + ".part", out + f".failed{attempt}")
                if "limit" in str((r["result"] or {}).get("text")).lower(): sys.exit("usage limit: " + r["result"]["text"])
                print("FAILED", t["id"], rep, (r["result"] or {}).get("text"), r["stderr"][:200], flush=True)
            else: sys.exit("two failures in a row; stopping")
    print("done", ledger(led))

def ctx(u): return u["input_tokens"] + u["cache_creation_input_tokens"] + u["cache_read_input_tokens"]

def loads(r): return [(skill_of(c), c) for c in r["calls"] if skill_of(c)]

def judge(t, broad, r):
    ls = loads(r); names = [n for n, _ in ls]; got = list(dict.fromkeys(names))
    need = t["expected"]; met = [any(s in got for s in g) for g in need]
    ok = {s for g in need for s in g}; allowed = ok | set(t.get("companions", [])) | set(broad)
    if need: allowed.add(ROUTER)
    wrong = [s for s in got if s not in allowed]
    surplus = sum(max(0, sum(s in got for s in g) - 1) for g in need if not set(g) & set(t.get("companions", [])))
    firsts = [c["at"] for n, c in ls if n in ok]
    return {"id": t["id"], "class": t["class"], "got": got, "success": all(met) if need else not wrong, "strict": all(met) and not wrong and not surplus if need else not got,
            "missed": len(met) - sum(met), "wrong": len(wrong), "wrong_names": wrong, "router": ROUTER in got, "catalogs": sum("/catalog/" in str((c.get("input") or {}).get("file_path", "")) for c in r["calls"]), "surplus": surplus, "broad": sum(s in broad and s not in ok for s in got),
            "first_ctx": ctx(r["responses"][0]["usage"]), "end_ctx": ctx(r["responses"][-1]["usage"]), "sum_in": sum(ctx(x["usage"]) for x in r["responses"]),
            "responses": len(r["responses"]), "follow_up": bool(r.get("follow_up_after")),
            "met_before": sum(any(n in g and c["response"] <= (r.get("follow_up_after") or 999) for n, c in ls) for g in need), "usd": r["result"]["total_cost_usd"], "t_choice": max(firsts) if firsts else None, "wall": r["wall_s"], "stopped": r["stopped"]}

def boot(groups):
    """95 % interval of the mean, resampling whole tasks: repeats of one task are not independent."""
    rnd = random.Random(SEED); g = list(groups); ms = []
    for _ in range(10000):
        s = [x for _ in g for x in rnd.choice(g)]; ms.append(sum(s) / len(s))
    ms.sort(); return ms[249], ms[9749]

def score(a):
    T = json.load(open(a.tasks)); rows = []
    for t in T["tasks"]:
        for rep in range(1, 100):
            p = os.path.join(a.results, f"{t['id']}-{rep}.json")
            if os.path.exists(p): rows.append({**judge(t, T["broad"], json.load(open(p))), "rep": rep})
    json.dump(rows, open(a.results.rstrip("/") + "-scored.json", "w"), indent=1)
    cls = list(dict.fromkeys(t["class"] for t in T["tasks"])); needs = {t["id"] for t in T["tasks"] if t["expected"]}
    print("| class | tasks | sessions | success | 95 % interval | per round | strict | missed needs | wrong loads | surplus | broad loads |\n|---|---|---|---|---|---|---|---|---|---|---|")
    def line(name, rs):
        by = {}; rd = {}
        for x in rs: by.setdefault(x["id"], []).append(x["success"]); rd.setdefault(x["rep"], []).append(x["success"])
        lo, hi = boot(by.values()); pr = [f"{100*sum(v)/len(v):.0f}" for _, v in sorted(rd.items())]
        S = lambda k: sum(x[k] for x in rs)
        print(f"| {name} | {len(by)} | {len(rs)} | {S('success')}/{len(rs)} ({100*S('success')/len(rs):.0f} %) | {100*lo:.0f}–{100*hi:.0f} % | {', '.join(pr)} % | {S('strict')} | {S('missed')} | {S('wrong')} | {S('surplus')} | {S('broad')} |")
    for c in cls: line(c, [x for x in rows if x["class"] == c])
    line("all that need a skill", [x for x in rows if x["id"] in needs])
    print("\n| class | first context | context at stop, median (range) | summed input, median | responses, median | usd, median (sum) | seconds to choice, median (range) |\n|---|---|---|---|---|---|---|")
    for c in cls + ["all"]:
        rs = [x for x in rows if c in ("all", x["class"])]; m = lambda k: st.median(x[k] for x in rs)
        tc = [x["t_choice"] for x in rs if x["t_choice"] is not None]
        print(f"| {c} | {m('first_ctx'):.0f} | {m('end_ctx'):.0f} ({min(x['end_ctx'] for x in rs)}–{max(x['end_ctx'] for x in rs)}) | {m('sum_in'):.0f} | {m('responses'):.0f} | {m('usd'):.3f} ({sum(x['usd'] for x in rs):.2f}) | {f'{st.median(tc):.1f} ({min(tc):.1f}–{max(tc):.1f})' if tc else '–'} |")
    print("\n| task | success | loads per session |\n|---|---|---|")
    for t in T["tasks"]:
        rs = [x for x in rows if x["id"] == t["id"]]
        if rs: print(f"| {t['id']} | {sum(x['success'] for x in rs)}/{len(rs)} | {'; '.join(','.join(x['got']) or '–' for x in rs)} |")

def rows_of(a, d):
    broad = json.load(open(a.tasks))["broad"]
    return {(t["id"], n): judge(t, broad, json.load(open(p))) for t in chosen(a) for n in range(1, 100) if os.path.exists(p := os.path.join(d, f"{t['id']}-{n}.json"))}

def paired(tasks, A, B, key):
    """Mean over tasks of (B - A), and its 95 % interval from resampling tasks."""
    def mean(X, t): v = [x[key] for (i, _), x in X.items() if i == t]; return sum(v) / len(v)
    d = [mean(B, t) - mean(A, t) for t in tasks]; rnd = random.Random(SEED)
    ms = sorted(sum(rnd.choice(d) for _ in d) / len(d) for _ in range(10000))
    return sum(d) / len(d), ms[249], ms[9749]

def compare(a):
    T = chosen(a); A, B = rows_of(a, a.baseline), rows_of(a, a.router); cls = list(dict.fromkeys(t["class"] for t in T))
    pick = lambda X, ids: [x for (i, _), x in X.items() if i in ids]
    need = [t["id"] for t in T if t["expected"]]; none = [t["id"] for t in T if not t["expected"]]
    groups = [(c, [t["id"] for t in T if t["class"] == c]) for c in cls] + [("all with a need", need), ("all", need + none)]
    rate = lambda rs: f"{sum(x['success'] for x in rs)}/{len(rs)} ({100*sum(x['success'] for x in rs)/len(rs):.0f} %)"
    print("| class | baseline | router | difference, points (95 %) | wrong A/B | router loaded | catalog reads |\n|---|---|---|---|---|---|---|")
    for n, ids in groups:
        ra, rb = pick(A, ids), pick(B, ids); m, lo, hi = paired(ids, A, B, "success")
        print(f"| {n} | {rate(ra)} | {rate(rb)} | {100*m:+.1f} ({100*lo:+.0f} to {100*hi:+.0f}) | {sum(x['wrong'] for x in ra)}/{sum(x['wrong'] for x in rb)} | {sum(x['router'] for x in rb)}/{len(rb)} | {sum(x['catalogs'] for x in rb)} |")
    med = lambda rs, k: st.median([x[k] for x in rs if x[k] is not None] or [float("nan")])
    print("\n| class | first context | context at stop | summed input | responses | seconds to last needed load | usd, sum |\n|---|---|---|---|---|---|---|")
    for n, ids in groups:
        ra, rb = pick(A, ids), pick(B, ids); f = lambda k, p: f"{med(ra, k):.{p}f} / {med(rb, k):.{p}f}"
        # over all tasks a session that missed a need has no last needed load, so its time would flatter it
        ta, tb = ([x for x in r if x["success"] or not n.startswith("all")] for r in (ra, rb))
        print(f"| {n} | {f('first_ctx', 0)} | {f('end_ctx', 0)} | {f('sum_in', 0)} | {f('responses', 0)} | {med(ta, 't_choice'):.1f} / {med(tb, 't_choice'):.1f} | {sum(x['usd'] for x in ra):.2f} / {sum(x['usd'] for x in rb):.2f} |")
    print("\n| task | baseline | router | router loaded | loads, router arm |\n|---|---|---|---|---|")
    for t in T:
        ra, rb = pick(A, [t["id"]]), pick(B, [t["id"]])
        print(f"| {t['id']} | {sum(x['success'] for x in ra)}/{len(ra)} | {sum(x['success'] for x in rb)}/{len(rb)} | {sum(x['router'] for x in rb)} | {'; '.join(','.join(x['got']) or '–' for x in rb)} |")
    print("\nsessions without a need that loaded anything:", sum(bool(x["got"]) for x in pick(A, none)), "/", sum(bool(x["got"]) for x in pick(B, none)))
    json.dump({n: [{"id": i, "rep": r, **x} for (i, r), x in X.items()] for n, X in (("baseline", A), ("router", B))}, open(a.router.rstrip("/") + "-compared.json", "w"), indent=1)

p = argparse.ArgumentParser(); s = p.add_subparsers(dest="cmd", required=True)
q = s.add_parser("run"); q.add_argument("tasks"); q.add_argument("project"); q.add_argument("results"); q.add_argument("--repeats", type=int, required=True)
q.add_argument("--ledger", default=os.path.join(HERE, "ledger.jsonl")); q.add_argument("--skip"); q.add_argument("--only"); q.add_argument("--max-sessions", type=int, default=150); q.add_argument("--max-usd", type=float, default=14)
q = s.add_parser("score"); q.add_argument("tasks"); q.add_argument("results")
q = s.add_parser("compare"); q.add_argument("tasks"); q.add_argument("baseline"); q.add_argument("router"); q.add_argument("--skip")
a = p.parse_args(); {"run": run, "score": score, "compare": compare}[a.cmd](a)
