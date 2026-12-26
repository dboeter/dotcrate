import type { ComponentType, Preset, Runtime, State } from "../api/types";
import { typeName } from "./session";

/** "a", "a and b", "a, b and c". */
export function listed(names: string[]): string {
  return names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

export function presetOf(s: State, name: string): Preset | undefined {
  return s.presets.find((p) => p.name === name);
}

/** Why a component that a runtime selects is on it, as a sentence. */
export function whySelected(s: State, rt: Runtime, type: ComponentType): string {
  const list = rt.lists[type];
  if (list?.preset) {
    const others = (presetOf(s, list.preset)?.runtimes ?? []).filter((r) => r !== rt.name);
    return `Preset ${list.preset} selects it${others.length ? `, for ${listed(others)} too` : ""}`;
  }
  return list?.mode === "all" ? `${rt.name} takes all ${typeName(type, 2)}` : "Picked by name";
}

/** Why install.yml selects the runtime's components of this type. */
export function reason(s: State, rt: Runtime, type: ComponentType): string {
  const list = rt.lists[type];
  if (list?.preset) {
    const others = (presetOf(s, list.preset)?.runtimes ?? []).filter((r) => r !== rt.name);
    return `preset ${list.preset}${others.length ? `, also used by ${listed(others)}` : ""}`;
  }
  if (!list || list.mode === "none") return "nothing selected";
  return list.mode === "all" ? `all ${type}` : "its own list";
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
