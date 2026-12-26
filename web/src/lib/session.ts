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

export function needsReview(c: Component) {
  return c.selected && (c.approval === "needs-review" || c.approval === "refused");
}

export function unapproved(s: State): number {
  return s.components.filter(needsReview).length;
}

/**
 * Check errors in selected components that block install. An error in a
 * component no runtime selects stays listed in Files, but install never reads it.
 */
export function blockingErrors(s: State): number {
  return s.findings.filter((f) => f.level === "error" && !f.unselected).length;
}

/** What the checks noted, without the reminders to review: a review is work of its own. */
export function checkNotes(s: State): Finding[] {
  return s.findings.filter((f) => !(f.gate === "vetted" && f.level === "warning"));
}

/** Installed names for components the config no longer has. They keep the plan from composing. */
export function goneOverrides(s: State): Override[] {
  return s.overrides.filter((o) => !s.components.some((c) => c.key.ref === o.key.ref));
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
    if (p.path && (label === p.path || label.startsWith(p.path + "/")) && p.path.length > (best?.path.length ?? -1)) best = p;
  }
  if (!best) return ["", label];
  if (label === best.path) return [best.short ?? best.path, ""];
  return [(best.short ?? best.path) + "/", label.slice(best.path.length + 1)];
}

/** Whether a filter text q (already lowercased) is in a path, as the server sent it or as a list shows it. */
export function pathHas(label: string, q: string, prefixes: Prefix[]): boolean {
  const [pre, rest] = splitPath(label, prefixes);
  return label.toLowerCase().includes(q) || (pre + rest).toLowerCase().includes(q);
}
