import { describe, expect, it } from "vitest";
import type { Runtime, State } from "../src/api/types";
import { state as answer } from "../src/api/golden/state";
import { listed, presetEffect, presetUse, whySelected } from "../src/lib/presets";

const golden = answer.state;
const ref = (label: string) => ({ label, ref: `r-${label}` });
const component = (name: string, on: string[]) => ({
  ...golden.components[0]!,
  id: `skills/own/${name}`,
  name,
  installed: ref(name),
  runtimes: Object.fromEntries(["claude", "codex", "pi"].map((r) => [r, on.includes(r) ? ("included" as const) : ("excluded" as const)])),
});
const runtime = (name: string, mode: "all" | "list", preset: string): Runtime => ({
  name,
  installed: true,
  types: ["skills", "agents"],
  lists: { skills: { mode, names: [], exclude: [], preset }, agents: { mode: "all", names: [], exclude: [], preset: "" } },
});
const session: State = {
  ...golden,
  components: [component("a", ["claude", "codex", "pi"]), component("b", ["claude", "codex"]), component("c", ["pi"])],
  runtimes: [runtime("claude", "list", "shared"), runtime("codex", "list", "shared"), runtime("pi", "list", "")],
  presets: [{ name: "shared", list: { mode: "list", names: [ref("a"), ref("b")], exclude: [], preset: "" }, runtimes: ["claude", "codex"], selects: [ref("a"), ref("b")], problem: "" }],
};

describe("presets", () => {
  it("lists names as prose", () => {
    expect([listed([]), listed(["a"]), listed(["a", "b"]), listed(["a", "b", "c"])]).toEqual(["", "a", "a and b", "a, b and c"]);
  });

  it("says why a runtime has a component", () => {
    const [claude, , pi] = session.runtimes;
    expect(whySelected(session, claude!, "skills")).toBe("Preset shared selects it, for codex too");
    expect(whySelected(session, claude!, "agents")).toBe("claude takes all agent definitions");
    expect(whySelected(session, pi!, "skills")).toBe("Picked by name");
    expect(presetUse(session, claude!, "skills")).toBe("preset shared, also used by codex");
    expect(presetUse(session, pi!, "skills")).toBe("");
  });

  it("shows what a runtime gains and loses by taking a preset", () => {
    expect(presetEffect(session, "pi", session.presets[0]!)).toEqual({ added: ["b"], removed: ["c"] });
    expect(presetEffect(session, "codex", session.presets[0]!)).toEqual({ added: [], removed: [] });
  });
});
