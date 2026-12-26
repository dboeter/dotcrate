import type { DiffLine, FileDiff } from "../api/types";

/** Neighbouring lines of a diff that show together, or fold together. */
export interface Span {
  folded: boolean;
  lines: DiffLine[];
}

const context = 3;
/** A fold takes a line itself, and a click to undo: it has to be worth that. */
const worthFolding = 5;

/** Cuts a diff into the changes with a few lines around them, and the unchanged lines between. */
export function spansOf(lines: DiffLine[]): Span[] {
  const near = lines.map(() => false);
  lines.forEach((l, i) => {
    if (l.op !== " ") near.fill(true, Math.max(0, i - context), i + context + 1);
  });
  const spans: Span[] = [];
  for (let from = 0; from < lines.length; ) {
    let to = from;
    while (to < lines.length && near[to] === near[from]) to++;
    const folded = !near[from] && to - from >= worthFolding;
    const run = lines.slice(from, to);
    const last = spans.at(-1);
    if (last && !folded && !last.folded) last.lines.push(...run);
    else spans.push({ folded, lines: run });
    from = to;
  }
  return spans;
}

export function countsOf(f: FileDiff): { added: number; removed: number } {
  let added = 0;
  let removed = 0;
  for (const l of f.lines) {
    if (l.op === "+") added++;
    else if (l.op === "-") removed++;
  }
  return { added, removed };
}

/**
 * The files that start folded, so that a very long comparison still opens
 * at once (a browser draws 5,000 lines in about 0.1 s). A file on its own
 * is always open.
 */
export function foldedAtFirst(files: FileDiff[], budget = 5000): Set<string> {
  const folded = new Set<string>();
  if (files.length < 2) return folded;
  let left = budget;
  for (const f of files) {
    const size = spansOf(f.lines).reduce((n, s) => n + (s.folded ? 1 : s.lines.length), 0);
    if (size > left) folded.add(f.path);
    else left -= size;
  }
  return folded;
}
