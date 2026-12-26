import { createContext } from "svelte";
import type { Verb } from "../api/types";

/** How a run ended. A refused one changed nothing. */
export type Ending = "done" | "failed" | "refused";

/** What a screen can ask of the frame around it. */
export interface Shell {
  /** Runs a verb to its end and reports the result. Install applies only the plan with this digest. */
  run: (verb: Verb, planDigest?: string) => Promise<Ending>;
  openReport: () => void;
  /** Whether the dock asks to confirm an uninstall. */
  readonly uninstalling: boolean;
  answerUninstall: (yes: boolean) => void;
}

export const [useShell, provideShell] = createContext<Shell>();
