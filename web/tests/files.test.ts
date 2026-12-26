import { describe, expect, it } from "vitest";
import type { PlanRecord, State, Verdict } from "../src/api/types";
import { state as answer } from "../src/api/golden/state";
import { byOutcome, outcome, shortName } from "../src/lib/changes";
import { packsOf, recordFinder } from "../src/lib/files";
import { pathIn, splitPath } from "../src/lib/session";

const verdict = (path: string, more: Partial<Verdict> = {}): Verdict => ({
  code: "OK", owner: "claude", runtime: "claude", destination: { label: path, ref: path }, key: "", reason: "", action: "",
  componentId: "", type: "", origin: "", component: "", installed: "", edited: false, adoptable: false, ...more,
});
const skill = (name: string, file: string) => verdict(`/home/u/.claude/skills/${name}/${file}`, { type: "skills", installed: name, componentId: `skills/own/${name}` });

describe("the words for one file", () => {
  it("says what install does with it, and when it takes no backup", () => {
    const of = (more: Partial<Verdict>) => outcome(verdict("/x", more));
    expect(of({ code: "MISSING" })).toBe("new");
    expect(of({ code: "DRIFTED" })).toBe("replaced, after a backup");
    expect(of({ code: "DRIFTED", edited: true })).toBe("edited, and replaced after a backup");
    // core backs a settings file up only when the value in it was edited
    expect(of({ code: "DRIFTED", key: "/model" })).toBe("replaced, and backed up first if you edited it");
    expect(of({ code: "INVALID", reason: "it is a link" })).toBe("stops the install: it is a link");
    expect(of({ code: "STALE", action: "delete" })).toBe("removed");
    expect(of({ code: "STALE", action: "retire" })).toBe("removed, after a backup");
    expect(of({ code: "STALE", action: "release" })).toBe("edited, so it stays, no longer managed");
    expect(of({ code: "STALE", action: "release-other" })).toBe("not placed by DotCrate, so it stays");
  });

  it("names a file from its component on, and one without a component by its name", () => {
    const of = (path: string, type = "", installed = "") => shortName(verdict(path, { type, installed }));
    expect(of("/home/u/.claude/skills/a/docs/x.md", "skills", "a")).toBe("docs/x.md");
    expect(of("/home/u/.claude/agents/a.md", "agents", "a")).toBe("a.md");
    expect(of("/home/u/.claude/CLAUDE.md")).toBe("CLAUDE.md");
    // another directory of its name, above the component or in it, is not the component
    expect(of("/home/a/.claude/skills/a/SKILL.md", "skills", "a")).toBe("SKILL.md");
    expect(of("/home/a/.claude/skills/a/a/x.md", "skills", "a")).toBe("a/x.md");
    // on Windows
    expect(of("C:\\Users\\u\\.claude\\skills\\a\\docs\\x.md", "skills", "a")).toBe("docs\\x.md");
    expect(of("C:\\Users\\u\\.claude\\agents\\a.md", "agents", "a")).toBe("a.md");
  });

  it("names a file of the config from its component on too", () => {
    const of = (preview: string, path: string) => pathIn({ ...answer.state.components[0]!, preview: { label: preview, ref: preview } }, path);
    expect(of("/c/skills/a/SKILL.md", "/c/skills/a/SKILL.md")).toBe("SKILL.md");
    expect(of("/c/skills/a/SKILL.md", "/c/skills/a/a/x.md")).toBe("a/x.md");
    expect(of("/c/agents/a.md", "/c/agents/a.md")).toBe("a.md");
    expect(of("C:\\c\\hooks\\a\\HOOK.md", "C:\\c\\hooks\\a\\bin\\x.sh")).toBe("bin\\x.sh");
    expect(of("C:\\c\\agents\\a.md", "C:\\c\\agents\\a.md")).toBe("a.md");
  });

  it("shortens the start of a path, also on Windows", () => {
    expect(splitPath("/home/u/.claude/a.md", [{ path: "/home/u", short: "~" }])).toEqual(["~/", ".claude/a.md"]);
    expect(splitPath("C:\\Users\\u\\.claude\\a.md", [{ path: "C:\\Users\\u", short: "~" }])).toEqual(["~\\", ".claude\\a.md"]);
    expect(splitPath("/home/user2/a.md", [{ path: "/home/u", short: "~" }])).toEqual(["", "/home/user2/a.md"]);
  });

  it("puts files with the same outcome together", () => {
    const files = [verdict("/a", { code: "MISSING" }), verdict("/b", { code: "DRIFTED" }), verdict("/c", { code: "MISSING" })];
    const runs = byOutcome(files.map((v) => ({ verdict: v, effect: "add" as const })));
    expect(runs.map((r) => [r.text, r.files.map((f) => f.verdict.destination.label)])).toEqual([["new", ["/a", "/c"]], ["replaced, after a backup", ["/b"]]]);
  });
});

describe("the list of all files", () => {
  it("puts the runtime's own files first and its components by name", () => {
    const packs = packsOf([
      skill("b", "SKILL.md"),
      skill("a", "SKILL.md"),
      skill("b", "docs/x.md"),
      verdict("/home/u/.claude/agents/a.md", { type: "agents", installed: "a", componentId: "agents/own/a" }),
      verdict("/home/u/.claude/CLAUDE.md"),
    ]);
    expect(packs.map((p) => [p.name, p.type, p.folder, p.files.length])).toEqual([
      ["", "", "", 1],
      ["a", "agents", "/home/u/.claude/agents", 1],
      ["a", "skills", "/home/u/.claude/skills/a", 1],
      ["b", "skills", "/home/u/.claude/skills/b", 2],
    ]);
  });

  it("finds the directory of a component, whatever file comes first", () => {
    expect(packsOf([skill("a", "a/x.md"), skill("a", "SKILL.md")]).map((p) => p.folder)).toEqual(["/home/u/.claude/skills/a"]);
    const at = (file: string) => verdict(`C:\\Users\\u\\.claude\\skills\\a\\${file}`, { type: "skills", installed: "a", componentId: "skills/own/a" });
    expect(packsOf([at("docs\\x.md"), at("SKILL.md")]).map((p) => p.folder)).toEqual(["C:\\Users\\u\\.claude\\skills\\a"]);
  });

  it("finds the record of a file, also when two components write one settings file", () => {
    const at = { label: "/s.json", ref: "/s.json" };
    const record = (componentId: string, line: string): PlanRecord => ({
      line, kind: "merge", owner: "claude", source: at, destination: at, componentId, origin: "", component: "", installed: "", renderer: "",
    });
    const session: State = { ...answer.state, records: [record("", "settings"), record("hooks/own/h", "hook")] };
    const find = recordFinder(session);
    expect(find(verdict("/s.json", { componentId: "hooks/own/h" }))?.line).toBe("hook");
    expect(find(verdict("/s.json"))?.line).toBe("settings");
    expect(find(verdict("/other"))).toBeUndefined();
  });
});
