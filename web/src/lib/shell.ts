import { createContext } from "svelte";
import type { Verb } from "../api/types";

/** What a screen can ask of the frame around it. */
export interface Shell {
  /** Runs a verb to its end and reports the result. Install applies only the plan with this digest. */
  run: (verb: Verb, planDigest?: string) => Promise<void>;
  /** How often this page changed the runtimes, also by a run that failed halfway. */
  readonly applied: number;
  openReport: () => void;
  /** Whether the dock asks to confirm an uninstall. */
  readonly uninstalling: boolean;
  answerUninstall: (yes: boolean) => void;
}

export const [useShell, provideShell] = createContext<Shell>();
