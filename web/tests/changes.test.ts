import { describe, expect, it } from "vitest";
import type { Component, State, Verdict } from "../src/api/types";
import { state as answer } from "../src/api/golden/state";
import { byOutcome, changesOf, countOf, effectOf, sentence } from "../src/lib/changes";
import { cellsOf, ruleOf, shownRuntimes } from "../src/lib/grid";

const ref = (label: string) => ({ label, ref: `r-${label}` });
/** A verdict of one file: of a component when `name` is set, else of the runtime. */
const verdict = (code: Verdict["code"], runtime: string, name: string, file: string, more: Partial<Verdict> = {}): Verdict => ({
  code,
  owner: code === "STALE" ? "" : runtime,
  runtime,
  destination: ref(`/home/u/.${runtime}/${name ? `skills/${name}/` : ""}${file}`),
  key: "",
  reason: "",
  action: "",
  componentId: name ? `skills/own/${name}` : "",
  type: name ? "skills" : "",
  origin: "own",
  component: name,
  installed: name,
  edited: false,
  adoptable: false,
  ...more,
});
const session = (status: Verdict[], more: Partial<State> = {}): State => ({ ...answer.state, status, ...more });
const summary = (status: Verdict[]) => changesOf(session(status)).map((c) => [c.runtime, c.name, c.effect, c.files.length]);

describe("what the next install does", () => {
  it("names the effect of every verdict", () => {
    const of = (code: Verdict["code"], action: Verdict["action"] = "") => effectOf(verdict(code, "claude", "a", "SKILL.md", { action }));
    expect([of("OK"), of("MISSING"), of("DRIFTED"), of("INVALID")]).toEqual(["", "add", "replace", "blocked"]);
    expect((["delete", "retire", "release", "release-other", "refuse", "none"] as const).map((a) => of("STALE", a))).toEqual([
      "remove", "remove", "keep", "keep", "blocked", "gone",
    ]);
  });

  it("groups files by runtime and component, and leaves out what stays as it is", () => {
    expect(
      summary([
        verdict("OK", "claude", "same", "SKILL.md"),
        verdict("MISSING", "claude", "new", "SKILL.md"),
        verdict("MISSING", "claude", "new", "docs/more.md"),
        verdict("MISSING", "codex", "new", "SKILL.md"),
        verdict("STALE", "codex", "old", "SKILL.md", { action: "delete" }),
      ]),
    ).toEqual([
      ["claude", "new", "add", 2],
      ["codex", "new", "add", 1],
      ["codex", "old", "remove", 1],
    ]);
  });

  it("calls a component changed when only some of its files are new, gone or different", () => {
    expect(
      summary([
        verdict("OK", "claude", "a", "SKILL.md"),
        verdict("MISSING", "claude", "a", "docs/new.md"),
        verdict("DRIFTED", "claude", "b", "SKILL.md"),
        verdict("OK", "claude", "c", "SKILL.md"),
        verdict("STALE", "claude", "c", "docs/old.md", { action: "retire" }),
      ]),
    ).toEqual([
      ["claude", "a", "change", 1],
      ["claude", "b", "change", 1],
      ["claude", "c", "change", 1],
    ]);
  });

  it("keeps an edited copy apart from a removal, and a refusal above all", () => {
    expect(
      summary([
        verdict("STALE", "claude", "edited", "SKILL.md", { action: "release" }),
        verdict("STALE", "claude", "mixed", "SKILL.md", { action: "release" }),
        verdict("STALE", "claude", "mixed", "docs/a.md", { action: "delete" }),
        verdict("STALE", "claude", "gone", "SKILL.md", { action: "none" }),
        verdict("STALE", "claude", "odd", "SKILL.md", { action: "refuse" }),
        verdict("STALE", "claude", "odd", "docs/a.md", { action: "delete" }),
      ]),
    ).toEqual([
      ["claude", "edited", "keep", 1],
      ["claude", "mixed", "remove", 2],
      ["claude", "gone", "gone", 1],
      ["claude", "odd", "blocked", 2],
    ]);
  });

  it("lists the keys of a settings file under that file", () => {
    const keyed = (code: Verdict["code"], key: string) => verdict(code, "claude", "", "settings.json", { key });
    const [settings, ...rest] = changesOf(session([keyed("OK", "/env"), keyed("MISSING", "/hooks"), keyed("DRIFTED", "/model")]));
    expect(rest).toEqual([]);
    expect(settings).toMatchObject({ name: "settings.json", type: "", effect: "change" });
    expect(settings!.files.map((f) => [f.verdict.key, f.effect])).toEqual([["/hooks", "add"], ["/model", "replace"]]);
  });

  it("says it in one sentence, counting a component once over its runtimes", () => {
    const say = (...status: Verdict[]) => sentence(changesOf(session(status)));
    expect(say(verdict("MISSING", "claude", "a", "SKILL.md"), verdict("MISSING", "codex", "a", "SKILL.md"))).toBe("The next install adds 1 component.");
    expect(
      say(
        verdict("MISSING", "claude", "a", "SKILL.md"),
        verdict("MISSING", "claude", "b", "SKILL.md"),
        verdict("DRIFTED", "claude", "c", "SKILL.md"),
        verdict("STALE", "claude", "d", "SKILL.md", { action: "delete" }),
        verdict("DRIFTED", "claude", "", "settings.json"),
      ),
    ).toBe("The next install adds 2 components, changes 1, removes 1 and writes 1 runtime file.");
    expect(say(verdict("DRIFTED", "claude", "", "settings.json"), verdict("DRIFTED", "codex", "", "config.toml"))).toBe("The next install writes 2 runtime files.");
    // DotCrate's own index follows every selection, so alone it is worth a word and beside others none
    const index = verdict("DRIFTED", "shared", "", "skill-index.txt", { runtime: "" });
    expect(say(index)).toBe("The next install updates DotCrate's own skill index.");
    expect(say(index, verdict("MISSING", "claude", "a", "SKILL.md"))).toBe("The next install adds 1 component.");
    expect(say(verdict("STALE", "claude", "a", "SKILL.md", { action: "release" }))).toBe("The next install stops managing 1 edited copy, which stays.");
    expect(say(verdict("MISSING", "claude", "b", "SKILL.md"), verdict("STALE", "claude", "a", "SKILL.md", { action: "release" }))).toBe("The next install adds 1 component and stops managing 1 edited copy.");
    expect(say(verdict("STALE", "claude", "a", "SKILL.md", { action: "none" }))).toBe("The next install only tidies its records.");
    expect(say(verdict("INVALID", "claude", "", "settings.json"))).toBe("1 file stops the next install.");
    expect(say(verdict("INVALID", "claude", "a", "SKILL.md"), verdict("INVALID", "claude", "a", "more.md"), verdict("OK", "claude", "a", "b.md"))).toBe("2 files stop the next install.");
    expect(say()).toBe("");
  });

  it("counts what the sentence names, so a component on three runtimes is one change", () => {
    const count = (...status: Verdict[]) => countOf(changesOf(session(status)));
    expect(count(...["claude", "codex", "pi"].map((r) => verdict("MISSING", r, "a", "SKILL.md")))).toBe(1);
    expect(
      count(
        verdict("MISSING", "claude", "a", "SKILL.md"),
        verdict("DRIFTED", "claude", "b", "SKILL.md"),
        verdict("DRIFTED", "codex", "b", "SKILL.md"),
        verdict("STALE", "claude", "c", "SKILL.md", { action: "release" }),
        verdict("DRIFTED", "claude", "", "settings.json", { key: "/env" }),
        verdict("DRIFTED", "claude", "", "settings.json", { key: "/model" }),
        verdict("DRIFTED", "codex", "", "config.toml"),
        verdict("DRIFTED", "shared", "", "skill-index.txt", { runtime: "" }),
      ),
    ).toBe(5);
    expect(count(verdict("STALE", "", "", "", { destination: ref("/old/a.md"), action: "delete" }), verdict("STALE", "", "", "", { destination: ref("/old/b.md"), action: "delete" }))).toBe(1);
    // what stops the install is in the list too
    expect(count(verdict("INVALID", "claude", "a", "SKILL.md"), verdict("INVALID", "codex", "a", "SKILL.md"))).toBe(1);
    // alone, the index is the one thing to install
    expect(count(verdict("DRIFTED", "shared", "", "skill-index.txt", { runtime: "" }))).toBe(1);
    expect(count()).toBe(0);
  });

  it("counts a component once, also when the runtimes differ in what happens to it", () => {
    const of = (...status: Verdict[]) => [sentence(changesOf(session(status))), countOf(changesOf(session(status)))];
    const [isNew, changes] = [verdict("MISSING", "claude", "a", "SKILL.md"), verdict("DRIFTED", "codex", "a", "SKILL.md")];
    const leaves = verdict("STALE", "codex", "a", "SKILL.md", { action: "delete" });
    const stays = (runtime: string) => verdict("STALE", runtime, "a", "SKILL.md", { action: "release" });
    expect(of(isNew, changes)).toEqual(["The next install changes 1 component.", 1]);
    expect(of(isNew, leaves)).toEqual(["The next install changes 1 component.", 1]);
    expect(of(leaves, isNew, verdict("DRIFTED", "pi", "b", "SKILL.md"))).toEqual(["The next install changes 2 components.", 2]);
    // an edited copy is not a component: each runtime has its own
    expect(of(stays("claude"), stays("codex"))).toEqual(["The next install stops managing 2 edited copies, which stay.", 2]);
    expect(of(isNew, stays("codex"))).toEqual(["The next install adds 1 component and stops managing 1 edited copy.", 2]);
  });

  it("tells a runtime's own file that is written from one that goes and one that stays", () => {
    const of = (...status: Verdict[]) => [sentence(changesOf(session(status))), countOf(changesOf(session(status)))];
    const own = (code: Verdict["code"], action: Verdict["action"] = "", key = "") => verdict(code, "claude", "", key ? "settings.json" : "CLAUDE.md", { action, key });
    expect(of(own("MISSING"))).toEqual(["The next install writes 1 runtime file.", 1]);
    expect(of(own("STALE", "delete"))).toEqual(["The next install removes 1 runtime file.", 1]);
    expect(of(own("STALE", "release"))).toEqual(["The next install stops managing 1 edited copy, which stays.", 1]);
    expect(of(own("STALE", "release-other"), own("OK", "", "/env"))).toEqual(["The next install stops managing 1 edited copy, which stays.", 1]);
    // a settings file loses a key, not itself
    expect(of(own("STALE", "delete", "/model"))).toEqual(["The next install writes 1 runtime file.", 1]);
    expect(of(own("STALE", "none"))).toEqual(["The next install only tidies its records.", 0]);
  });

  it("tells a copy somebody edited from one the config moved on from", () => {
    const files = [{ edited: true }, {}, {}].map((more, i) => ({ verdict: verdict("DRIFTED", "claude", "a", `${i}.md`, more), effect: "replace" as const }));
    expect(byOutcome(files).map((run) => run.files.length)).toEqual([1, 2]);
  });
});

describe("files no runtime reads", () => {
  const stray = (path: string, action: Verdict["action"], key = "") => verdict("STALE", "", "", "", { destination: ref(path), action, key });
  const index = verdict("DRIFTED", "shared", "", "skill-index.txt", { runtime: "" });
  const strays = [stray("/old/.claude/skills/a/SKILL.md", "delete"), stray("/old/.claude/CLAUDE.md", "delete"), stray("/old/.claude/settings.json", "release", "/model")];

  it("are one change of their own, not a part of DotCrate's index", () => {
    const all = changesOf(session([index, ...strays, verdict("MISSING", "claude", "a", "SKILL.md")]));
    expect(all.map((c) => [c.place, c.runtime, c.effect, c.files.length])).toEqual([
      ["runtime", "claude", "add", 1],
      ["elsewhere", "", "remove", 3],
      ["index", "", "change", 1],
    ]);
    expect(sentence(all)).toBe("The next install adds 1 component and removes 2 files outside your runtimes.");
  });

  it("are a reason to install when nothing is selected, which the index alone is not", () => {
    const idle = answer.state.components.map((c) => ({ ...c, selected: false }));
    const oldIndex = stray("/home/u/.dotcrate/skill-index.txt", "delete");
    expect(changesOf(session([oldIndex], { components: idle }))).toEqual([]);
    expect(changesOf(session([oldIndex, ...strays], { components: idle })).map((c) => c.place)).toEqual(["elsewhere", "index"]);
  });
});

describe("the grid", () => {
  const component = (name: string, runtimes: Component["runtimes"]): Component => ({ ...answer.state.components[0]!, id: `skills/own/${name}`, name, installed: ref(name), runtimes });

  it("gives each component and runtime the state its slot shows", () => {
    const cell = cellsOf(
      changesOf(
        session([
          verdict("OK", "claude", "a", "SKILL.md"),
          verdict("MISSING", "codex", "a", "SKILL.md"),
          verdict("DRIFTED", "pi", "a", "SKILL.md"),
          verdict("STALE", "claude", "b", "SKILL.md", { action: "delete" }),
          verdict("STALE", "codex", "b", "SKILL.md", { action: "release" }),
        ]),
      ),
    );
    const a = component("a", { claude: "included", codex: "included", pi: "included", opencode: "unsupported" });
    const b = component("b", { claude: "excluded", codex: "not-selected", pi: "excluded" });
    expect(["claude", "codex", "pi", "opencode", "unknown"].map((r) => cell(a, r))).toEqual(["in", "add", "change", "unsupported", "unsupported"]);
    expect(["claude", "codex", "pi"].map((r) => cell(b, r))).toEqual(["remove", "keep", "off"]);
  });

  it("says of a slot that it stops the install, selected or not", () => {
    const cell = cellsOf(changesOf(session([verdict("INVALID", "claude", "a", "SKILL.md"), verdict("STALE", "codex", "a", "SKILL.md", { action: "refuse" })])));
    const a = component("a", { claude: "included", codex: "not-selected" });
    expect(["claude", "codex"].map((r) => cell(a, r))).toEqual(["blocked", "blocked"]);
  });

  it("claims nothing about a selected component while there is no plan", () => {
    const cell = cellsOf([], false);
    const a = component("a", { claude: "included", codex: "not-selected", opencode: "unsupported" });
    expect(["claude", "codex", "opencode"].map((r) => cell(a, r))).toEqual(["chosen", "off", "unsupported"]);
  });

  it("says a list's rule in two words or three", () => {
    const list = (mode: "all" | "list" | "none", names: string[] = [], exclude: string[] = [], preset = "") => ({ mode, names: names.map(ref), exclude: exclude.map(ref), preset });
    expect(ruleOf(list("all"))).toBe("all");
    expect(ruleOf(list("all", [], ["a", "b"]))).toBe("all but 2");
    expect(ruleOf(list("list", ["a", "b"]))).toBe("2 picked");
    expect(ruleOf(list("list"))).toBe("none");
    expect(ruleOf(list("none"))).toBe("none");
    expect(ruleOf(list("list", ["a"], [], "core"))).toBe("preset core");
    expect(ruleOf(undefined)).toBe("none");
  });

  it("sets aside the runtimes that are neither here nor used", () => {
    const runtime = (name: string, installed: boolean) => ({ name, installed, types: ["skills"], lists: {} });
    const s = session([], {
      runtimes: [runtime("claude", true), runtime("codex", false), runtime("pi", false)],
      components: [component("a", { claude: "excluded", codex: "included", pi: "not-selected" })],
    });
    const { shown, idle } = shownRuntimes(s);
    expect([shown.map((r) => r.name), idle.map((r) => r.name)]).toEqual([["claude", "codex"], ["pi"]]);
    // a click that empties a column does not take it away
    expect(shownRuntimes(s, idle.map((r) => r.name)).idle).toEqual([]);
    // with nothing installed and nothing chosen there is nothing to set apart
    const fresh = shownRuntimes(session([], { runtimes: [runtime("claude", false), runtime("pi", false)], components: [] }));
    expect([fresh.shown.length, fresh.idle.length]).toEqual([2, 0]);
  });
});
