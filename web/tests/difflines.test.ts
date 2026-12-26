import { describe, expect, it } from "vitest";
import type { DiffLine, FileDiff } from "../src/api/types";
import { countsOf, foldedAtFirst, spansOf } from "../src/lib/difflines";

const line = (op: DiffLine["op"], n: number): DiffLine => ({ op, text: `line ${n}`, eol: "lf", oldLine: op === "+" ? 0 : n, newLine: op === "-" ? 0 : n });
const same = (n: number, from = 1) => Array.from({ length: n }, (_, i) => line(" ", from + i));
const file = (path: string, change: FileDiff["change"], lines: DiffLine[]): FileDiff => ({ path, change, binary: false, lines, oldSize: 0, newSize: 0, oldSha256: "", newSha256: "" });

describe("a diff on screen", () => {
  it("folds long runs of unchanged lines and keeps every line", () => {
    const lines = [...same(20), line("-", 21), line("+", 21), ...same(30, 22), line("+", 52)];
    const spans = spansOf(lines);
    expect(spans.map((s) => [s.folded, s.lines.length])).toEqual([[true, 17], [false, 8], [true, 24], [false, 4]]);
    expect(spans.flatMap((s) => s.lines)).toEqual(lines);
  });

  it("does not fold a run that a fold would hardly shorten", () => {
    const lines = [line("+", 1), ...same(9, 2), line("+", 11)];
    expect(spansOf(lines).map((s) => s.folded)).toEqual([false]);
  });

  it("folds a file without changes as a whole", () => {
    expect(spansOf(same(40)).map((s) => [s.folded, s.lines.length])).toEqual([[true, 40]]);
    expect(spansOf([])).toEqual([]);
  });

  it("opens files until the page would get too long, small ones after a large one too", () => {
    const added = (path: string, n: number) => file(path, "added", Array.from({ length: n }, (_, i) => line("+", i + 1)));
    const files = [added("a", 100), added("big", 900), added("b", 200), file("edit", "changed", [...same(5000), line("+", 5001)])];
    expect([...foldedAtFirst(files, 500)]).toEqual(["big"]);
    // a review of one file is about that file, whatever its size
    expect([...foldedAtFirst([added("big", 900)], 500)]).toEqual([]);
  });

  it("counts the lines that come and go", () => {
    expect(countsOf(file("x", "changed", [...same(3), line("-", 4), line("+", 4), line("+", 5)]))).toEqual({ added: 2, removed: 1 });
  });
});
