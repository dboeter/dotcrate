import type { Component } from "../api/types";

/** The filter value for components without tags. A tag holds no comma, so this is none. */
export const untagged = ",";

/** Whether the tag filter keeps the component; "" keeps every one. */
export function matchesTag(c: Component, tag: string): boolean {
  if (!tag) return true;
  return tag === untagged ? !c.tags.length : c.tags.includes(tag);
}

/** Each tag in use and how many of the components have it, by name. */
export function byTag(components: Component[]): [tag: string, count: number][] {
  const counts = new Map<string, number>();
  for (const t of components.flatMap((c) => c.tags)) counts.set(t, (counts.get(t) ?? 0) + 1);
  return [...counts].sort(([a], [b]) => (a < b ? -1 : 1));
}

/** Typed tags, as the server stores them: lower case, sorted, each once. */
export function parseTags(text: string): string[] {
  return [...new Set(text.split(",").map((t) => t.trim().toLowerCase()).filter(Boolean))].sort();
}
