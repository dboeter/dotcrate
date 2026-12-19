import type { Component, ComponentType, Need, State, Verdict } from "../api/types";

/** The component types the config and its runtimes know, the most used first. */
export function typesOf(s: State): ComponentType[] {
  const all = [...new Set([...s.components.map((c) => c.type), ...s.runtimes.flatMap((r) => r.types)])];
  const n = (t: ComponentType) => s.components.filter((c) => c.type === t).length;
  return all.sort((a, b) => n(b) - n(a) || a.localeCompare(b));
}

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

/** Installed files that differ from the plan. */
export function driftedCount(s: State): number {
  return s.status.filter((v) => v.code !== "OK").length;
}

/**
 * Shared count for both the Files nav badge and the Issues tab: out-of-sync
 * installed files, non-vetted check findings (vetted warnings belong to the
 * Review badge), and a compose error if present.
 */
export function filesIssueCount(s: State): number {
  const nonVettedFindings = s.findings.filter((f) => !(f.gate === "vetted" && f.level === "warning")).length;
  return driftedCount(s) + nonVettedFindings + (s.planError ? 1 : 0);
}

/**
 * The highest-priority need from the server's canonical list (`app.Needs`),
 * ignoring unpinned sources when deciding install readiness.
 */
export function primaryNeed(s: State): Need | null {
  return s.needs.find((n) => n.kind !== "unpinned") ?? null;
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

/** Whether install deletes the file or key of a STALE verdict. */
export const isRemoved = (v: Verdict) => v.action === "delete" || v.action === "retire";

/** Whether install leaves the file or key of a STALE verdict and stops managing it. */
export const isKept = (v: Verdict) => v.action === "release" || v.action === "release-other";

/** What install does about a verdict of a destination or key the plan no longer names. */
export function staleLabel(v: Verdict): string {
  switch (v.action) {
    case "delete": return "Remove";
    case "retire": return "Back up and remove";
    case "release": return v.key ? "Stays, no longer managed" : "Edited: stays, no longer managed";
    case "release-other": return "Not placed by DotCrate: stays, no longer managed";
    case "refuse": return "Install stops: cannot handle this";
    case "none": return "Already gone";
    case "": return v.code;
  }
}

/** Index file differences once per state, keyed by facade component identity. */
export function componentDifferences(status: Verdict[]) {
  const changed = new Map<string, Set<string>>();
  for (const v of status) {
    if (v.code === "OK" || !v.componentId) continue;
    const owners = changed.get(v.componentId) ?? new Set<string>();
    owners.add(v.owner);
    changed.set(v.componentId, owners);
  }
  return (component: Component, owner?: string) => {
    const owners = changed.get(component.id);
    return !!owners && (!owner || owners.has(owner));
  };
}
