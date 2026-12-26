import { describe, expect, it } from "vitest";
import { layoutOf, sideOf } from "../src/lib/shape";

describe("the shape of the grid", () => {
  it("gives up the origin first, then the descriptions, then the air between the slots, and the table last", () => {
    const six = (room: number) => layoutOf(room, 6);
    expect(six(1384)).toEqual({ shape: "full", close: false });
    expect(six(1224)).toEqual({ shape: "described", close: false });
    expect(six(950)).toEqual({ shape: "names", close: false });
    expect(six(837)).toEqual({ shape: "names", close: true });
    expect(six(700).shape).toBe("cards");
    // fewer runtimes leave more room for the rest
    expect(layoutOf(837, 2).shape).toBe("described");
    expect(layoutOf(358, 3).shape).toBe("cards");
  });

  it("puts the details beside the grid only where the grid stays a table", () => {
    // a window of 1280 px leaves 1224 px for the page
    for (const [page, runtimes] of [[1224, 6], [1384, 6], [1504, 6], [1044, 4]] as const) {
      const side = sideOf(page, runtimes);
      expect(side, `${page} px`).toBeGreaterThanOrEqual(360);
      expect(side, `${page} px`).toBeLessThanOrEqual(460);
      expect(layoutOf(page - side - 20, runtimes).shape, `${page} px`).not.toBe("cards");
    }
    expect(sideOf(1064, 6)).toBe(0);
    expect(sideOf(844, 3)).toBe(0);
    expect(sideOf(358, 1)).toBe(0);
  });
});
