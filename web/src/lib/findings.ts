import type { Finding, FindingLevel, Ref } from "../api/types";

/** Where a note is about: a file, and the line in it when the check named one. */
export interface Place {
  path: Ref;
  line: number;
}

/** One note of the checks and every place it is about. */
export interface FindingGroup {
  level: FindingLevel;
  gate: string;
  message: string;
  /** Only in components no runtime selects, so it blocks nothing. */
  unselected: boolean;
  places: Place[];
}

/** Puts equal notes together: the errors that block first, then the other errors, then the warnings. */
export function groupFindings(findings: Finding[]): FindingGroup[] {
  const groups = new Map<string, FindingGroup>();
  for (const f of findings) {
    // the line a check starts its message with belongs to the place, not to the note
    const at = f.path ? /^line (\d+): (.+)$/s.exec(f.message) : null;
    const message = at?.[2] ?? f.message;
    const id = JSON.stringify([f.level, f.gate, message, f.unselected]);
    const group = groups.get(id) ?? { level: f.level, gate: f.gate, message, unselected: f.unselected, places: [] };
    if (f.path) group.places.push({ path: f.path, line: Number(at?.[1] ?? 0) });
    groups.set(id, group);
  }
  const rank = (g: FindingGroup) => (g.level === "error" ? (g.unselected ? 1 : 0) : 2);
  return [...groups.values()].sort((a, b) => rank(a) - rank(b));
}
