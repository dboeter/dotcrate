import { describe, expect, it } from "vitest";
import type { Need, State } from "../src/api/types";
import { state as answer } from "../src/api/golden/state";
import { nextStep } from "../src/lib/next";

const need = (kind: Need["kind"], count = 1): Need => ({ kind, count, text: `${kind} text` });
const own = { ...answer.state.components[0]!, selected: true };
const session = (needs: Need[], more: Partial<State> = {}): State => ({ ...answer.state, components: [own], status: [], findings: [], overrides: [], planError: "", needs, ...more });

describe("the next step", () => {
  it("takes the most urgent need, and an unpinned source is never the step", () => {
    expect(nextStep(session([need("plan"), need("check"), need("review")])).kind).toBe("plan");
    expect(nextStep(session([need("check", 2), need("review")]))).toMatchObject({ kind: "check", tone: "bad", count: 2, text: "2 errors in your config block install." });
    expect(nextStep(session([need("check")])).text).toBe("1 error in your config blocks install.");
    // the page counts each error once, also when the server names one twice
    const typo = { gate: "plan", level: "error" as const, message: "unknown skill", path: null, unselected: false };
    expect(nextStep(session([need("plan"), need("check", 2)], { planError: "unknown skill", findings: [typo] }))).toMatchObject({ kind: "plan", count: 1 });
    expect(nextStep(session([need("unpinned")])).kind).toBe("done");
  });

  it("asks for reviews before install", () => {
    expect(nextStep(session([need("review", 3), need("drift", 9)]))).toEqual({
      kind: "review", tone: "pending", count: 3, text: "3 borrowed components need your review before anything installs.",
    });
    expect(nextStep(session([need("review")])).text).toBe("1 borrowed component needs your review before anything installs.");
  });

  it("says what an install does", () => {
    const missing = { ...answer.state.status[1]!, code: "MISSING" as const };
    expect(nextStep(session([need("drift")], { status: [missing] }))).toMatchObject({ kind: "install", tone: "pending", text: "The next install adds 1 component." });
  });

  it("offers no install that a file on a runtime stops", () => {
    const status = ["SKILL.md", "more.md"].map((f) => ({ ...answer.state.status[1]!, code: "INVALID" as const, destination: { label: f, ref: f } }));
    expect(nextStep(session([need("drift", 2)], { status }))).toEqual({ kind: "blocked", tone: "bad", count: 2, text: "2 files stop the next install." });
  });

  it("tells an empty config, an empty selection and a finished one apart", () => {
    expect(nextStep(session([], { components: [] }))).toMatchObject({ kind: "start", tone: "quiet" });
    expect(nextStep(session([], { components: [{ ...own, selected: false }] }))).toMatchObject({ kind: "choose", tone: "quiet" });
    expect(nextStep(session([]))).toMatchObject({ kind: "done", tone: "good", text: "Everything matches your config." });
  });

  it("starts an empty config or selection with a choice, although the skill index is not written yet", () => {
    const index = { ...answer.state.status[1]!, code: "MISSING" as const, runtime: "", type: "" as const, installed: "", componentId: "" };
    expect(nextStep(session([need("drift")], { status: [index], components: [] })).kind).toBe("start");
    expect(nextStep(session([need("drift")], { status: [index], components: [{ ...own, selected: false }] })).kind).toBe("choose");
    expect(nextStep(session([need("drift")], { status: [index] })).kind).toBe("install");
  });

  it("repeats the server's words for edits that were not saved", () => {
    expect(nextStep(session([need("unsaved")]))).toMatchObject({ kind: "unsaved", tone: "bad", text: "unsaved text." });
  });
});
