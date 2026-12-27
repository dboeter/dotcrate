import { describe, expect, it } from "vitest";
import { state as answer } from "../src/api/golden/state";
import type { Finding, State } from "../src/api/types";
import { groupFindings } from "../src/lib/findings";
import { canReview, checkNotes, componentAt, errorCount, errorsIn, needsReview, planProblem } from "../src/lib/session";

const finding = (level: Finding["level"], message: string, path: string, unselected = false): Finding => ({
  gate: "static", level, message, path: path ? { label: path, ref: path } : null, unselected,
});
const summary = (findings: Finding[]) =>
  groupFindings(findings).map((g) => [g.level, g.message, g.unselected, g.places.map((p) => [p.path?.label ?? "", p.line])]);

describe("check notes", () => {
  it("puts the same note of many files in one group, errors that block first", () => {
    expect(
      summary([
        finding("warning", "code file", "a.py"),
        finding("error", "junk", "x", true),
        finding("warning", "code file", "b.py"),
        finding("error", "junk", "y"),
        finding("warning", "no path", ""),
      ]),
    ).toEqual([
      ["error", "junk", false, [["y", 0]]],
      ["error", "junk", true, [["x", 0]]],
      ["warning", "code file", false, [["a.py", 0], ["b.py", 0]]],
      ["warning", "no path", false, []],
    ]);
  });

  it("counts the line as part of the place, so one note stands once", () => {
    expect(
      summary([
        finding("warning", "line 9: eval", "a.md"),
        finding("warning", "line 17: base64 decode", "b.md"),
        finding("warning", "line 18: eval", "b.md"),
        // without a file the line says nothing on its own
        finding("warning", "line 3: eval", ""),
        finding("warning", "line 3 is long", "a.md"),
      ]),
    ).toEqual([
      ["warning", "eval", false, [["a.md", 9], ["b.md", 18]]],
      ["warning", "base64 decode", false, [["b.md", 17]]],
      ["warning", "line 3: eval", false, []],
      ["warning", "line 3 is long", false, [["a.md", 0]]],
    ]);
  });
});

describe("the errors of a config", () => {
  const session = (more: Partial<State>): State => ({ ...answer.state, components: [], overrides: [], findings: [], planError: "", ...more });

  it("tells one error once, although the checks repeat the plan's", () => {
    const typo = 'planner claude: skills: include list names unknown skill "betta"';
    const s = session({ planError: typo, findings: [finding("error", typo, "compose"), finding("error", "junk", "x"), finding("error", "junk", "y", true), finding("warning", "code file", "a.py")] });
    expect(planProblem(s)).toBe(typo);
    expect(checkNotes(s).map((f) => f.message)).toEqual(["junk", "junk", "code file"]);
    expect(errorCount(s)).toBe(2);
  });

  it("counts a name for a component that is gone instead of the errors it causes", () => {
    const cause = 'override key "own/compass" matches no discovered component (want origin/name)';
    const names = ["own/compass", "own/lantern"].map((label) => ({ key: { label, ref: label }, installed: "north" }));
    const s = session({ planError: `planner claude: ${cause}`, overrides: names, findings: [finding("error", cause, "install.yml"), finding("error", `planner claude: ${cause}`, "compose")] });
    expect(planProblem(s)).toBe("");
    expect(checkNotes(s)).toEqual([]);
    expect(errorCount(s)).toBe(2);
  });

  it("names the file that keeps a component from approval, not the refusal too", () => {
    const refusal = (path: string): Finding => ({ ...finding("error", "kit/lamp cannot be approved: unexpected file type", path), gate: "vetted" });
    const junk = finding("error", "unexpected file type", "/c/upstream/kit/lamp/core.bin");
    const s = session({ findings: [junk, refusal("/c/upstream/kit/lamp")] });
    expect(checkNotes(s)).toEqual([junk]);
    expect(errorCount(s)).toBe(1);
    // a refusal no other check explains stands on its own, also beside a component whose name starts the same
    expect(errorCount(session({ findings: [junk, refusal("/c/upstream/kit/lam")] }))).toBe(2);
    expect(errorCount(session({ findings: [refusal("/c/upstream/kit/lamp")] }))).toBe(1);
  });

  it("finds the errors in the files of one component", () => {
    const skill = { ...answer.state.components[0]!, preview: { label: "/c/skills/lamp/SKILL.md", ref: "1" } };
    const definition = { ...skill, type: "agents" as const, preview: { label: "/c/agents/lamp.md", ref: "2" } };
    const findings = [finding("error", "junk", "/c/skills/lamp/a/core.bin"), finding("error", "junk", "/c/skills/lamp-2/x"), finding("warning", "code file", "/c/skills/lamp/a.py"), finding("error", "no name", "/c/agents/lamp.md")];
    expect(errorsIn(session({ findings }), skill).map((f) => f.message)).toEqual(["junk"]);
    expect(errorsIn(session({ findings }), definition).map((f) => f.message)).toEqual(["no name"]);
    // and the component of a file
    const s = session({ components: [skill, definition] });
    expect(["/c/skills/lamp/a/core.bin", "/c/skills/lamp", "/c/agents/lamp.md", "/c/skills/lamp-2/x", "/c/install.yml"].map((p) => componentAt(s, p)?.type ?? "")).toEqual(["skills", "skills", "agents", "", ""]);
  });

  it("asks for no review that nobody can finish: a refusal is an error", () => {
    const c = { ...answer.state.components[0]!, selected: true };
    const of = (approval: typeof c.approval, selected = true) => [needsReview({ ...c, approval, selected }), canReview({ ...c, approval, selected })];
    expect(of("needs-review")).toEqual([true, true]);
    expect(of("refused")).toEqual([true, false]);
    expect(of("approved")).toEqual([false, false]);
    expect(of("needs-review", false)).toEqual([false, false]);
  });

  it("leaves a review to the reviews", () => {
    const reminder: Finding = { ...finding("warning", "needs review", ""), gate: "vetted" };
    expect(checkNotes(session({ findings: [reminder] }))).toEqual([]);
    expect(errorCount(session({}))).toBe(0);
  });
});
