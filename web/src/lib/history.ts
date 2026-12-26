import type { HistoryEntry, Pin } from "../api/types";

/** One commit, shortened, when every path has the same; else each path's own. */
export function shortPins(pins: Pin[]): string {
  const shas = [...new Set(pins.map((p) => p.sha || "unpinned"))];
  if (shas.length === 0) return "unpinned";
  if (shas.length === 1) return shas[0]!.slice(0, 10);
  return pins.map((p) => `${p.path} ${(p.sha || "unpinned").slice(0, 10)}`).join(", ");
}

export function samePins(a: Pin[], b: Pin[]): boolean {
  const key = (pins: Pin[]) => JSON.stringify(pins.map((p) => [p.path, p.sha]).sort());
  return key(a) === key(b);
}

export const when = (at: string) => new Date(at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });

/** When install kept a backup; its name is that time, in UTC and to the nanosecond. */
export function backupTime(name: string): string {
  const m = /^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)(\d\d)/.exec(name);
  if (!m) return name;
  const [, y, mo, d, h, mi, s] = m;
  return new Date(`${y}-${mo}-${d}T${h}:${mi}:${s}Z`).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" });
}

/** What a history entry was, in a few words. */
export function entryTitle(e: HistoryEntry): string {
  if (e.kind === "postpone") return "Update postponed";
  const what = { update: "Update", return: "Return to an earlier revision", add: "Add", fetch: "Fetch during install" }[e.kind];
  const end = { "": "", applied: "", partial: " stopped halfway", failed: " failed, nothing changed" }[e.outcome];
  return what + end;
}
