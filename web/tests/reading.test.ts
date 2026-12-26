import { describe, expect, it } from "vitest";
import type { FileDiff, Review } from "../src/api/types";
import { ReadingState } from "../src/lib/reading.svelte";

const file = (path: string, lines: number): FileDiff => ({
  path, change: "added", binary: false, oldSize: 0, newSize: 0, oldSha256: "", newSha256: "",
  lines: Array.from({ length: lines }, (_, i) => ({ op: "+", text: `line ${i}`, eol: "lf", oldLine: 0, newLine: i + 1 })),
});
const review = (files: FileDiff[], current: FileDiff[] = []) => ({ id: "r1", files, current }) as unknown as Review;

describe("what a review shows", () => {
  it("starts with the files that are too long closed, and counts those nobody opened", () => {
    const { folds } = new ReadingState(review([file("SKILL.md", 10), file("long.md", 9000), file("run.sh", 5), file("more.md", 9000)]));
    expect([[...folds.shut], folds.unread.size]).toEqual([["long.md", "more.md"], 2]);
    folds.flip("long.md");
    expect([[...folds.shut], folds.unread.size]).toEqual([["more.md"], 1]);
    // a file somebody closes again was open, and so was one that never started closed
    folds.flip("long.md");
    folds.flip("SKILL.md");
    expect([folds.shut.size, folds.unread.size]).toEqual([3, 1]);
    folds.openAll();
    expect([folds.shut.size, folds.unread.size]).toEqual([0, 0]);
  });

  it("keeps the closed files of each comparison apart", () => {
    const r = new ReadingState(review([file("SKILL.md", 10), file("long.md", 9000)], [file("SKILL.md", 2)]));
    r.current = true;
    expect([r.files[0]?.lines.length, r.folds.unread.size]).toEqual([2, 0]);
    r.current = false;
    expect([r.files[0]?.lines.length, r.folds.unread.size]).toEqual([10, 1]);
  });
});
