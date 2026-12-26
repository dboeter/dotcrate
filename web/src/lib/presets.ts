import type { ComponentType, Preset, Runtime, State } from "../api/types";
import { typeName } from "./session";

/** "a", "a and b", "a, b and c". */
export function listed(names: string[]): string {
  return names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

export function presetOf(s: State, name: string): Preset | undefined {
  return s.presets.find((p) => p.name === name);
}

/** The other runtimes that use the same preset. */
const sharing = (s: State, rt: Runtime, preset: string) => (presetOf(s, preset)?.runtimes ?? []).filter((r) => r !== rt.name);

/** Why a component that a runtime selects is on it, as a sentence. */
export function whySelected(s: State, rt: Runtime, type: ComponentType): string {
  const list = rt.lists[type];
  if (list?.preset) {
    const others = sharing(s, rt, list.preset);
    return `Preset ${list.preset} selects it${others.length ? `, for ${listed(others)} too` : ""}`;
  }
  return list?.mode === "all" ? `${rt.name} takes all ${typeName(type, 2)}` : "Picked by name";
}

/** The preset a runtime uses for a type, and who else uses it; empty when it has a list of its own. */
export function presetUse(s: State, rt: Runtime, type: ComponentType): string {
  const preset = rt.lists[type]?.preset;
  if (!preset) return "";
  const others = sharing(s, rt, preset);
  return `preset ${preset}${others.length ? `, also used by ${listed(others)}` : ""}`;
}

/** The skills a runtime would gain and lose by taking the preset. */
export function presetEffect(s: State, runtime: string, preset: Preset): { added: string[]; removed: string[] } {
  const now = s.components.filter((c) => c.type === "skills" && c.runtimes[runtime] === "included").map((c) => c.installed);
  const then = new Set(preset.selects.map((r) => r.ref));
  const has = new Set(now.map((r) => r.ref));
  return {
    added: preset.selects.filter((r) => !has.has(r.ref)).map((r) => r.label),
    removed: now.filter((r) => !then.has(r.ref)).map((r) => r.label),
  };
}
