import type { State } from "../api/types";
import { changesOf, sentence } from "./changes";
import { plural } from "./session";

/** The one thing to do next, which the dock names on every screen. */
export interface Step {
  kind: "unsaved" | "plan" | "check" | "review" | "install" | "start" | "choose" | "done";
  tone: "bad" | "pending" | "good" | "quiet";
  count: number;
  text: string;
}

/** The first need of the server's list, in the page's words. A source without a pin never holds up an install. */
export function nextStep(s: State): Step {
  const need = s.needs.find((n) => n.kind !== "unpinned");
  const count = need?.count ?? 0;
  switch (need?.kind) {
    case "unsaved":
      return { kind: "unsaved", tone: "bad", count, text: `${need.text}.` };
    case "plan":
      return { kind: "plan", tone: "bad", count, text: "Your config has an error, so there is nothing to install yet." };
    case "check":
      return { kind: "check", tone: "bad", count, text: `${plural(count, "check error")} ${count === 1 ? "blocks" : "block"} install.` };
    case "review":
      return {
        kind: "review", tone: "pending", count,
        text: `${plural(count, "borrowed component")} ${count === 1 ? "needs" : "need"} your review before anything installs.`,
      };
    case "drift":
      return { kind: "install", tone: "pending", count, text: sentence(changesOf(s)) || `${need.text}.` };
  }
  if (!s.components.length) return { kind: "start", tone: "quiet", count, text: "This config has no components yet." };
  if (!s.components.some((c) => c.selected)) return { kind: "choose", tone: "quiet", count, text: "Nothing is selected yet. Choose where each component goes." };
  return { kind: "done", tone: "good", count, text: "Everything matches your config." };
}
