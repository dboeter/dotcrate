import type { Component, ComponentType, Finding, Override, State } from "../api/types";

/** The component types the config and its runtimes know, the most used first. */
export function typesOf(s: State): ComponentType[] {
  const all = [...new Set([...s.components.map((c) => c.type), ...s.runtimes.flatMap((r) => r.types)])];
  const n = (t: ComponentType) => s.components.filter((c) => c.type === t).length;
  return all.sort((a, b) => n(b) - n(a) || a.localeCompare(b));
}

const typeNames: Record<string, readonly [one: string, many: string]> = {
  skills: ["skill", "skills"],
  agents: ["agent definition", "agent definitions"],
  hooks: ["hook", "hooks"],
};

/** What a component type is called, for one or for several. */
export function typeName(type: ComponentType, n = 1): string {
  const names = typeNames[type];
  return names ? names[n === 1 ? 0 : 1] : type;
}

/** The first letter as a capital, for a heading or a sentence that starts with a name of ours. */
export const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** "1 file", "2 files". */
export function plural(n: number, one: string, many = one + "s"): string {
  return `${n} ${n === 1 ? one : many}`;
}

/** Paths under the config directory or home shown from "<config>" or "~" in lists; the tooltip holds the whole path. */
export function shortPaths(s: State): Prefix[] {
  return [
    { path: s.configDir, short: "<config>" },
    { path: s.home, short: "~" },
  ];
}

/** Whether an install waits for its approval. A refused one is among them, although no review can approve it. */
export function needsReview(c: Component) {
  return canReview(c) || (c.selected && c.approval === "refused");
}

/** Whether a review can end that wait. */
export function canReview(c: Component) {
  return c.selected && c.approval === "needs-review";
}

/** How many reviews there are to do. */
export function unapproved(s: State): number {
  return s.components.filter(canReview).length;
}

/** Installed names for components the config no longer has. They keep the plan from composing. */
export function goneOverrides(s: State): Override[] {
  return s.overrides.filter((o) => !s.components.some((c) => c.key.ref === o.key.ref));
}

/** Whether a message is about an override of a component that is gone: the page lists those with a way to remove them. */
function ofGone(s: State): (message: string) => boolean {
  const keys = goneOverrides(s).map((o) => `override key "${o.key.label}"`);
  return (message) => keys.some((k) => message.includes(k));
}

/** Why there is no plan; empty when there is one, or when the names of gone components are the whole reason. */
export function planProblem(s: State): string {
  return ofGone(s)(s.planError) ? "" : s.planError;
}

const inside = (path: string, dir: string) => path === dir || path.startsWith(`${dir}/`) || path.startsWith(`${dir}\\`);

/** Whether an error only says that a component cannot be approved, and another error names the file in it that is the reason. */
function saidOfFile(f: Finding, all: Finding[]): boolean {
  const dir = f.gate === "vetted" ? f.path?.label : undefined;
  return !!dir && all.some((o) => o.gate !== "vetted" && o.level === "error" && !!o.path && inside(o.path.label, dir));
}

/** What the checks noted and the page says nowhere else: a review is work of its own, and the plan's error has its own place. */
export function checkNotes(s: State): Finding[] {
  const gone = ofGone(s);
  const elsewhere = (f: Finding) => (f.gate === "vetted" && f.level === "warning") || (!!s.planError && f.message === s.planError) || gone(f.message);
  return s.findings.filter((f) => !elsewhere(f) && !saidOfFile(f, s.findings));
}

/**
 * What has to be fixed before an install, each error once. An error in a
 * component no runtime selects is listed too, but install never reads it.
 */
export function errorCount(s: State): number {
  return checkNotes(s).filter((f) => f.level === "error" && !f.unselected).length + goneOverrides(s).length + (planProblem(s) ? 1 : 0);
}

/** Where a component's files are: a skill or a hook is a directory, an agent definition the file itself. */
const placeOf = (c: Component) => c.preview.label.replace(/[\\/](?:SKILL|HOOK)\.md$/, "");

/** A file of the config by its path inside its component. An agent definition is one file, so that gives its name. */
export function pathIn(c: Component, path: string): string {
  const place = placeOf(c);
  const end = path === place ? Math.max(place.lastIndexOf("/"), place.lastIndexOf("\\")) : place.length;
  return path.slice(end + 1);
}

/** The errors in the files of one component that block install. */
export function errorsIn(s: State, c: Component): Finding[] {
  return checkNotes(s).filter((f) => f.level === "error" && !f.unselected && !!f.path && inside(f.path.label, placeOf(c)));
}

/** The component a file of the config belongs to, if any. */
export function componentAt(s: State, path: string): Component | undefined {
  return s.components.find((c) => inside(path, placeOf(c)));
}

/** Paths shown whole, with the config and home prefixes in grey: for review surfaces. */
export function fullPaths(s: State): Prefix[] {
  return [{ path: s.configDir }, { path: s.home }];
}

/** A directory prefix that a path view sets in grey; `short`, when given, is shown in its place. */
export interface Prefix {
  path: string;
  short?: string;
}

/** A path split into its grey prefix (shortened when the prefix has a short form) and the rest. */
export function splitPath(label: string, prefixes: Prefix[]): readonly [string, string] {
  let best: Prefix | null = null;
  for (const p of prefixes) {
    if (p.path && inside(label, p.path) && p.path.length > (best?.path.length ?? -1)) best = p;
  }
  if (!best) return ["", label];
  if (label === best.path) return [best.short ?? best.path, ""];
  return [(best.short ?? best.path) + label.charAt(best.path.length), label.slice(best.path.length + 1)];
}

/** Whether a filter text q (already lowercased) is in a path, as the server sent it or as a list shows it. */
export function pathHas(label: string, q: string, prefixes: Prefix[]): boolean {
  const [pre, rest] = splitPath(label, prefixes);
  return label.toLowerCase().includes(q) || (pre + rest).toLowerCase().includes(q);
}
