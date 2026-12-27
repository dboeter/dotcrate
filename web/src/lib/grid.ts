import type { Component, List, Runtime, State } from "../api/types";
import type { Change } from "./changes";

/** What a slot of the grid shows for one component on one runtime. */
export type Cell = "in" | "add" | "change" | "remove" | "keep" | "blocked" | "off" | "chosen" | "unsupported";

export const cellText: Record<Cell, string> = {
  in: "In place",
  add: "Goes in with the next install",
  change: "Changes with the next install",
  remove: "Comes out with the next install",
  keep: "Not selected; an edited copy stays",
  blocked: "Stops the install",
  off: "Not selected",
  chosen: "Selected",
  unsupported: "Not supported",
};

/** Without a plan, nobody knows how a selected component stands on its runtimes. */
export function cellsOf(changes: Change[], planned = true): (c: Component, runtime: string) => Cell {
  const effects = new Map(changes.filter((x) => x.componentId).map((x) => [`${x.runtime}\n${x.componentId}`, x.effect]));
  return (c, runtime) => {
    const state = c.runtimes[runtime] ?? "unsupported";
    if (state === "unsupported") return state;
    if (!planned) return state === "included" ? "chosen" : "off";
    const effect = effects.get(`${runtime}\n${c.id}`);
    if (effect === "blocked") return effect;
    if (state === "included") {
      if (!effect) return "in";
      return effect === "add" ? "add" : "change";
    }
    return effect === "remove" || effect === "keep" ? effect : "off";
  };
}

/** What install.yml says for one runtime and type, short enough for a column head. */
export function ruleOf(list: List | undefined): string {
  if (!list) return "none";
  if (list.preset) return `preset ${list.preset}`;
  if (list.mode === "all") return list.exclude.length ? `all but ${list.exclude.length}` : "all";
  return list.names.length ? `${list.names.length} picked` : "none";
}

/** The runtimes worth a column, and those that are neither on this machine nor used by the config. `kept` names more that have one. */
export function shownRuntimes(s: State, kept: string[] = []): { shown: Runtime[]; idle: Runtime[] } {
  const used = (r: Runtime) => r.installed || kept.includes(r.name) || s.components.some((c) => c.runtimes[r.name] === "included");
  const shown = s.runtimes.filter(used);
  if (!shown.length) return { shown: s.runtimes, idle: [] };
  return { shown, idle: s.runtimes.filter((r) => !used(r)) };
}
