import type { Component, SearchSkipped, State } from "../api/types";
import { plural } from "./session";

/** A text cut at the places a query matches. */
export interface Part {
  text: string;
  match: boolean;
}

/** Cuts text at each match of query, ignoring case as the server does. */
export function markParts(text: string, query: string): Part[] {
  if (!query) return [{ text, match: false }];
  const re = new RegExp(`(${query.replace(/[\\^$.*+?()[\]{}|/]/g, "\\$&")})`, "giu");
  return text
    .split(re)
    .map((part, i) => ({ text: part, match: i % 2 === 1 }))
    .filter((p) => p.text);
}

/** A file cut around one line (1-based). */
export function aroundLine(content: string, line: number): { before: string; line: string; after: string } {
  let start = 0;
  for (let n = 1; n < line; n++) {
    const next = content.indexOf("\n", start);
    if (next < 0) break;
    start = next + 1;
  }
  const end = content.indexOf("\n", start);
  return end < 0
    ? { before: content.slice(0, start), line: content.slice(start), after: "" }
    : { before: content.slice(0, start), line: content.slice(start, end), after: content.slice(end) };
}

/**
 * Whether the state shows the installed names of install.yml. When one
 * override cannot be applied (its component is gone, or its name is
 * refused), the server lists every component under its shipped name.
 */
export function overridesApply(s: State): boolean {
  return s.overrides.every((o) => s.components.some((c) => c.key.ref === o.key.ref && c.installed.label === o.installed));
}

/** The components whose names meet one component's. */
export interface SameNames {
  /** They install under the same name, which the collision gate refuses. */
  clash: Component[];
  /** They ship under the same name but install under another one. */
  namesake: Component[];
}

/**
 * Compares the names within each type, over the whole library whatever is
 * selected, as the collision gate does (internal/check).
 */
export function sameNames(components: Component[]): (c: Component) => SameNames {
  const installed = new Map<string, Component[]>();
  const shipped = new Map<string, Component[]>();
  const add = (m: Map<string, Component[]>, name: string, c: Component) => {
    const key = `${c.type}\n${name}`;
    m.set(key, [...(m.get(key) ?? []), c]);
  };
  for (const c of components) {
    add(installed, c.installed.ref, c);
    add(shipped, c.name, c);
  }
  return (c) => {
    const clash = (installed.get(`${c.type}\n${c.installed.ref}`) ?? []).filter((o) => o.id !== c.id);
    const namesake = (shipped.get(`${c.type}\n${c.name}`) ?? []).filter((o) => o.id !== c.id && !clash.includes(o));
    return { clash, namesake };
  };
}

/** What a search did not read, as sentences; empty when it read everything. */
export function skippedText(s: SearchSkipped): string {
  const files = [
    [s.binary, "binary"],
    [s.large, "over 1 MiB"],
    [s.nonRegular, "links or special files"],
    [s.unreadable, "unreadable"],
  ] as const;
  const total = files.reduce((sum, [n]) => sum + n, 0);
  const out: string[] = [];
  if (total) {
    const why = files.filter(([n]) => n).map(([n, what]) => `${n} ${what}`).join(", ");
    out.push(`${plural(total, "item")} not searched: ${why}.`);
  }
  if (s.outside) out.push(`${plural(s.outside, "component")} with files outside the config searched by name only.`);
  return out.join(" ");
}
