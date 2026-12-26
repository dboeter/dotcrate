import { describe, expect, it } from "vitest";
import type { Need, State } from "../src/api/types";
import { state as answer } from "../src/api/golden/state";
import { nextStep } from "../src/lib/next";

const need = (kind: Need["kind"], count = 1): Need => ({ kind, count, text: `${kind} text` });
const own = { ...answer.state.components[0]!, selected: true };
const session = (needs: Need[], more: Partial<State> = {}): State => ({ ...answer.state, components: [own], status: [], needs, ...more });

describe("the next step", () => {
  it("takes the most urgent need, and an unpinned source is never the step", () => {
    expect(nextStep(session([need("plan"), need("check"), need("review")])).kind).toBe("plan");
    expect(nextStep(session([need("check", 2), need("review")]))).toMatchObject({ kind: "check", tone: "bad", text: "2 check errors block install." });
    expect(nextStep(session([need("check")])).text).toBe("1 check error blocks install.");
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

  it("tells an empty config, an empty selection and a finished one apart", () => {
    expect(nextStep(session([], { components: [] }))).toMatchObject({ kind: "start", tone: "quiet" });
    expect(nextStep(session([], { components: [{ ...own, selected: false }] }))).toMatchObject({ kind: "choose", tone: "quiet" });
    expect(nextStep(session([]))).toMatchObject({ kind: "done", tone: "good", text: "Everything matches your config." });
  });

  it("repeats the server's words for edits that were not saved", () => {
    expect(nextStep(session([need("unsaved")]))).toMatchObject({ kind: "unsaved", tone: "bad", text: "unsaved text." });
  });
});
