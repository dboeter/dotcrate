import { describe, expect, it } from "vitest";
import { AddDraft } from "../src/lib/adddraft.svelte";

describe("the picks of an offer", () => {
  it("picks several or puts them back, and leaves alone what a filter hides", () => {
    const draft = new AddDraft();
    draft.pick(["x"], true);
    draft.pick(["y", "z"], true);
    draft.pick(["y", "z"], true);
    expect([...draft.picked].sort()).toEqual(["x", "y", "z"]);
    draft.pick(["y", "z"], false);
    expect(draft.picked).toEqual(["x"]);
  });
});
