import { describe, expect, it } from "vitest";
import type { HistoryEntry, Report } from "../src/api/types";
import { backupTime, entryTitle, samePins, shortPins } from "../src/lib/history";
import { tellsMore } from "../src/lib/jobs";

const pin = (path: string, sha: string) => ({ path, sha });

describe("pins", () => {
  it("names one commit once, however many paths have it", () => {
    expect(shortPins([pin("a", "0123456789abcdef"), pin("b", "0123456789abcdef")])).toBe("0123456789");
    expect(shortPins([pin("a", "0123456789abcdef"), pin("b", "")])).toBe("a 0123456789, b unpinned");
    expect(shortPins([])).toBe("unpinned");
  });

  it("compares them in any order", () => {
    expect(samePins([pin("a", "1"), pin("b", "2")], [pin("b", "2"), pin("a", "1")])).toBe(true);
    expect(samePins([pin("a", "1")], [pin("a", "2")])).toBe(false);
  });
});

describe("the history of a source", () => {
  it("says what was done and how it ended", () => {
    const entry = (kind: HistoryEntry["kind"], outcome: HistoryEntry["outcome"]) => entryTitle({ kind, outcome } as HistoryEntry);
    expect(entry("update", "applied")).toBe("Update");
    expect(entry("return", "partial")).toBe("Return to an earlier revision stopped halfway");
    expect(entry("add", "failed")).toBe("Add failed, nothing changed");
    expect(entry("postpone", "")).toBe("Update postponed");
  });
});

describe("a backup", () => {
  it("shows the time in its name, which is in UTC, as local time", () => {
    const at = new Date(Date.UTC(2026, 10, 3, 14, 5, 9)).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" });
    expect(backupTime("20261103T140509.123456789Z")).toBe(at);
  });

  it("shows any other name as it is", () => {
    expect(backupTime("before-the-move")).toBe("before-the-move");
  });
});

describe("a report", () => {
  it("is worth opening only when it holds more than the error the notice shows", () => {
    const report: Report = { verb: "install", changes: [], findings: [], lines: [], failed: true, unrecorded: "" };
    expect(tellsMore(undefined)).toBe(false);
    expect(tellsMore(report)).toBe(false);
    expect(tellsMore({ ...report, lines: ["skill own/alpha"] })).toBe(true);
    expect(tellsMore({ ...report, unrecorded: "the disk is full" })).toBe(true);
  });
});
