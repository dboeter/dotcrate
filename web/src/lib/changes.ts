import type { ComponentType, State, Verdict } from "../api/types";
import { plural } from "./session";

/** What install does with one file, or with one key of a settings file. */
export type Effect = "add" | "replace" | "remove" | "keep" | "gone" | "blocked";

/** The effect of a verdict; empty when the file is as planned. */
export function effectOf(v: Verdict): Effect | "" {
  if (v.code === "MISSING") return "add";
  if (v.code === "DRIFTED") return "replace";
  if (v.code === "INVALID") return "blocked";
  if (v.code !== "STALE") return "";
  switch (v.action) {
    case "delete":
    case "retire":
      return "remove";
    case "release":
    case "release-other":
      return "keep";
    case "refuse":
      return "blocked";
    default:
      return "gone";
  }
}

/**
 * Who reads a file: a runtime; DotCrate itself, which keeps an index of the
 * skills; or nobody any more, when only an earlier install knew the place.
 */
export type Place = "runtime" | "index" | "elsewhere";

/** What the files of a place stand under: the name of the runtime, or what they are. */
export function titleOf(place: Place, runtime: string): string {
  return { runtime, index: "DotCrate's own skill index", elsewhere: "Files outside your runtimes" }[place];
}

export function placeOf(v: Verdict): Place {
  if (v.runtime) return "runtime";
  // the plan has one file without a runtime; an old index has only its name to go by
  return v.code !== "STALE" || /[\\/]skill-index\.txt$/.test(v.destination.label) ? "index" : "elsewhere";
}

export interface FileEffect {
  verdict: Verdict;
  effect: Effect;
}

/** What install does on one runtime with one component, or with one file of the runtime itself. The files elsewhere are one change. */
export interface Change {
  key: string;
  place: Place;
  /** Empty in any other place than a runtime. */
  runtime: string;
  /** Empty for a file no component decides. */
  type: ComponentType | "";
  /** The installed name of the component, else the name of the file; empty for the files elsewhere. */
  name: string;
  /** Empty when the config no longer has the component. */
  componentId: string;
  effect: "add" | "change" | "remove" | "keep" | "gone" | "blocked";
  /** The files install touches or lets go; the ones that stay as planned are left out. */
  files: FileEffect[];
}

// the server sends the paths of its own system, so a Windows path has no slash
const separatorOf = (path: string) => (path.includes("/") ? "/" : "\\");
const baseName = (path: string) => path.slice(path.lastIndexOf(separatorOf(path)) + 1);

/** A file's path inside its component, or its name when it stands on its own. */
export function shortName(v: Verdict): string {
  const path = v.destination.label;
  // the one in the folder of its type: others of its name can stand above the component and in it
  const folder = ["", v.type, v.installed, ""].join(separatorOf(path));
  const at = v.installed ? path.indexOf(folder) : -1;
  return at < 0 ? baseName(path) : path.slice(at + folder.length);
}

/** What install does with the file, in words that finish "this file is …" or stand alone. */
export function outcome(v: Verdict): string {
  if (v.code === "MISSING") return "new";
  // a settings file is backed up only when the value in it was edited (core.md, Merge)
  if (v.code === "DRIFTED" && v.key) return "replaced, and backed up first if you edited it";
  if (v.code === "DRIFTED") return v.edited ? "edited, and replaced after a backup" : "replaced, after a backup";
  if (v.code === "INVALID") return `stops the install: ${v.reason || "DotCrate cannot handle this file"}`;
  if (v.code === "OK") return "as planned";
  switch (v.action) {
    case "delete":
      return "removed";
    case "retire":
      return "removed, after a backup";
    case "release":
      return v.key ? "stays, no longer managed" : "edited, so it stays, no longer managed";
    case "release-other":
      return "not placed by DotCrate, so it stays";
    case "refuse":
      return "stops the install: DotCrate cannot handle this file";
    default:
      return "already gone";
  }
}

function groupKey(v: Verdict): string {
  // nothing says which of these belong together
  if (placeOf(v) === "elsewhere") return "elsewhere";
  return JSON.stringify(v.installed ? [v.runtime, v.type, v.installed] : [v.runtime, v.destination.ref]);
}

/**
 * One word for a component or a file. It is new, or gone, only when all of
 * it is; anything else is a change. A removal that leaves an edited file
 * behind is still a removal, and its files say which one stays.
 */
function overall(all: Verdict[], files: FileEffect[]): Change["effect"] {
  const only = (...effects: Effect[]) => files.every((f) => effects.includes(f.effect));
  if (files.some((f) => f.effect === "blocked")) return "blocked";
  if (all.some((v) => v.code !== "STALE")) return files.length === all.length && only("add") ? "add" : "change";
  if (only("gone")) return "gone";
  return only("keep", "gone") ? "keep" : "remove";
}

/**
 * What the next install does, by runtime in the order of the state, and
 * within it by component. DotCrate's own skill index follows the
 * components: with nothing selected it is no reason to install.
 */
export function changesOf(s: State): Change[] {
  const groups = new Map<string, Verdict[]>();
  for (const v of s.status) {
    const key = groupKey(v);
    const group = groups.get(key);
    if (group) group.push(v);
    else groups.set(key, [v]);
  }
  const out: Change[] = [];
  for (const [key, all] of groups) {
    const files = all.flatMap((verdict) => {
      const effect = effectOf(verdict);
      return effect ? [{ verdict, effect }] : [];
    });
    const first = all[0];
    if (!files.length || !first) continue;
    const place = placeOf(first);
    out.push({
      key,
      place,
      runtime: first.runtime,
      type: first.installed ? first.type : "",
      name: place === "elsewhere" ? "" : first.installed || baseName(first.destination.label),
      componentId: all.find((v) => v.componentId)?.componentId ?? "",
      effect: overall(all, files),
      files,
    });
  }
  if (!s.components.some((c) => c.selected) && out.every((c) => c.place === "index")) return [];
  const order = s.runtimes.map((r) => r.name);
  const rank = (c: Change) => ({ runtime: order.indexOf(c.runtime), elsewhere: order.length, index: order.length + 1 })[c.place];
  return out.sort((a, b) => rank(a) - rank(b));
}

/** The files of a change by what happens to them. */
export function byOutcome(files: FileEffect[]): { text: string; files: FileEffect[] }[] {
  const runs = new Map<string, FileEffect[]>();
  for (const f of files) {
    const text = outcome(f.verdict);
    const run = runs.get(text);
    if (run) run.push(f);
    else runs.set(text, [f]);
  }
  return [...runs].map(([text, run]) => ({ text, files: run }));
}

/** The files that keep install from starting: it checks them all before it writes one. */
export const stopping = (changes: Change[]): number => changes.flatMap((c) => c.files).filter((f) => f.effect === "blocked").length;

/**
 * The changes as a reader counts them: one component on three runtimes is
 * one component. It is new, or removed, only when it is so on each of them.
 * The edited copy that stays on a runtime is a thing of its own.
 */
function tally(changes: Change[]) {
  const effects = new Map<string, Change["effect"]>();
  for (const c of changes) {
    if (!c.type || c.effect === "keep" || c.effect === "gone") continue;
    // the collision gate allows a type only one component of a name, so there is no plan with two
    const id = `${c.type}\n${c.name}`;
    effects.set(id, (effects.get(id) ?? c.effect) === c.effect ? c.effect : "change");
  }
  const components = (effect: Change["effect"]) => [...effects.values()].filter((e) => e === effect).length;
  const here = changes.filter((c) => c.place === "runtime");
  const own = here.filter((c) => !c.type && c.effect !== "keep" && c.effect !== "gone");
  // a settings file loses keys, not itself
  const goes = own.filter((c) => c.effect === "remove" && !c.files.some((f) => f.verdict.key)).length;
  return {
    components: effects.size,
    added: components("add"),
    changed: components("change"),
    removed: components("remove"),
    kept: here.filter((c) => c.effect === "keep").length,
    written: own.length - goes,
    goes,
    strays: changes.flatMap((c) => (c.place === "elsewhere" ? c.files : [])).filter((f) => f.effect === "remove").length,
    index: changes.some((c) => c.place === "index" && c.effect !== "gone"),
  };
}

/** How many changes there are, as the sentence adds them up, with those that stop the install. */
export function countOf(changes: Change[]): number {
  const t = tally(changes);
  const n = t.components + t.kept + t.written + t.goes + (t.strays ? 1 : 0);
  return n || (t.index ? 1 : 0);
}

/** The effects of the changes in one sentence; empty when there are none. */
export function sentence(changes: Change[]): string {
  const blocked = stopping(changes);
  if (blocked) return `${plural(blocked, "file")} ${blocked === 1 ? "stops" : "stop"} the next install.`;
  const { added, changed, removed, kept, written, goes, strays, index } = tally(changes);
  const parts: string[] = [];
  const say = (verb: string, n: number) => {
    if (n) parts.push(`${verb} ${parts.length ? n : plural(n, "component")}`);
  };
  say("adds", added);
  say("changes", changed);
  say("removes", removed);
  if (written) parts.push(`writes ${plural(written, "runtime file")}`);
  if (goes) parts.push(`removes ${plural(goes, "runtime file")}`);
  if (strays) parts.push(`removes ${plural(strays, "file")} outside your runtimes`);
  if (kept) parts.push(`stops managing ${plural(kept, "edited copy", "edited copies")}${parts.length ? "" : `, which ${kept === 1 ? "stays" : "stay"}`}`);
  if (parts.length) return `The next install ${parts.length > 1 ? `${parts.slice(0, -1).join(", ")} and ${parts.at(-1)}` : parts[0]}.`;
  if (index) return "The next install updates DotCrate's own skill index.";
  return changes.length ? "The next install only tidies its records." : "";
}
