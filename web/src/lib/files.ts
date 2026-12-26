import type { ComponentType, PlanRecord, State, Verdict } from "../api/types";
import { shortName } from "./changes";

/** The files of one component on one runtime, or those of the runtime itself. */
export interface Pack {
  id: string;
  /** Empty for the runtime's own files. */
  name: string;
  type: ComponentType | "";
  /** Where the component stands; empty for the runtime's own files, which share no place. */
  folder: string;
  files: Verdict[];
}

/** Puts the files of one runtime together: its own first, then those of each component by name. */
export function packsOf(files: Verdict[]): Pack[] {
  const packs = new Map<string, Pack>();
  for (const v of files) {
    const id = v.installed ? `${v.type} ${v.installed}` : "";
    const label = v.destination.label;
    const pack = packs.get(id) ?? {
      id,
      name: v.installed,
      type: v.installed ? v.type : "",
      folder: v.installed ? label.slice(0, label.length - shortName(label, v.installed).length - 1) : "",
      files: [],
    };
    pack.files.push(v);
    packs.set(id, pack);
  }
  return [...packs.values()].sort((a, b) => a.name.localeCompare(b.name) || a.type.localeCompare(b.type));
}

/** Finds the plan record of a file. Several records can write one settings file: the one of its component counts. */
export function recordFinder(s: State): (v: Verdict) => PlanRecord | undefined {
  const at = new Map<string, PlanRecord[]>();
  for (const r of s.records) {
    const all = at.get(r.destination.ref);
    if (all) all.push(r);
    else at.set(r.destination.ref, [r]);
  }
  return (v) => {
    const all = at.get(v.destination.ref) ?? [];
    return all.find((r) => r.componentId === v.componentId) ?? all[0];
  };
}
