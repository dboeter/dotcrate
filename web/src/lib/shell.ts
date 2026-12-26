import { createContext } from "svelte";
import type { Verb } from "../api/types";

/** What a screen can ask of the frame around it. */
export interface Shell {
  /** Runs a verb to its end, reports the result, and says whether it succeeded. Install applies only the plan with this digest. */
  run: (verb: Verb, planDigest?: string) => Promise<boolean>;
  openReport: () => void;
  /** Whether the dock asks to confirm an uninstall. */
  readonly uninstalling: boolean;
  answerUninstall: (yes: boolean) => void;
}

export const [useShell, provideShell] = createContext<Shell>();
