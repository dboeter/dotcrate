import { describe, expect, it } from "vitest";
import type { Finding } from "../src/api/types";
import { groupFindings } from "../src/lib/findings";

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
