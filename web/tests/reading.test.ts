import { describe, expect, it } from "vitest";
import type { FileDiff, Review } from "../src/api/types";
import { ReadingState } from "../src/lib/reading.svelte";

const file = (path: string, lines: number): FileDiff => ({
  path, change: "added", binary: false, oldSize: 0, newSize: 0, oldSha256: "", newSha256: "",
  lines: Array.from({ length: lines }, (_, i) => ({ op: "+", text: `line ${i}`, eol: "lf", oldLine: 0, newLine: i + 1 })),
});
const review = (files: FileDiff[], current: FileDiff[] = []) => ({ id: "r1", files, current }) as unknown as Review;

describe("reading a review", () => {
  it("counts only when every file has been open", () => {
    const r = new ReadingState(review([file("SKILL.md", 10), file("long.md", 9000), file("run.sh", 5), file("more.md", 9000)]));
    expect([...r.folds.shut]).toEqual(["long.md", "more.md"]);
    expect([r.whole, r.hint]).toEqual([false, "2 files are still closed."]);
    r.folds.flip("long.md");
    expect([r.whole, r.hint]).toEqual([false, "1 file is still closed."]);
    // closing it again takes nothing back, and opening what was never closed adds nothing
    r.folds.flip("long.md");
    r.folds.flip("SKILL.md");
    r.folds.flip("SKILL.md");
    expect(r.hint).toBe("1 file is still closed.");
    r.folds.openAll();
    expect([r.whole, r.folds.shut.size, r.hint]).toEqual([true, 0, "Read to the end to approve."]);
    r.ended = true;
    expect(r.hint).toBe("");
  });

  it("does not count beside the files in the config, which nobody has to have approved", () => {
    const r = new ReadingState(review([file("SKILL.md", 10)], [file("SKILL.md", 2)]));
    r.current = true;
    expect([r.whole, r.files[0]?.lines.length]).toEqual([false, 2]);
    expect(r.hint).toContain("can leave out lines you never approved");
    r.current = false;
    expect([r.whole, r.hint]).toEqual([true, "Read to the end to approve."]);
  });
});
