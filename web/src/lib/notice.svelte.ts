import { ApiError } from "../api/client";

export interface NoticeAction {
  label: string;
  run: () => void;
}

/** Auto-dismiss durations for non-error toasts; errors stay until dismissed. */
export const SUCCESS_TTL = 5000;
export const ACTION_TTL = 8000;

/** The one line, floating at the foot of the window, that reports the last action. */
export const notice = $state<{ text: string; error: boolean; action: NoticeAction | null }>({
  text: "",
  error: false,
  action: null,
});

let timer: ReturnType<typeof setTimeout> | null = null;
let paused = false;

function clearTimer(): void {
  if (timer !== null) {
    clearTimeout(timer);
    timer = null;
  }
}

function schedule(): void {
  clearTimer();
  if (!notice.text || notice.error || paused) return;
  const ms = notice.action ? ACTION_TTL : SUCCESS_TTL;
  timer = setTimeout(() => {
    timer = null;
    notice.text = "";
    notice.action = null;
  }, ms);
}

export function say(text: string, error = false, action: NoticeAction | null = null): void {
  notice.text = text;
  notice.error = error;
  notice.action = action;
  paused = false;
  schedule();
}

/** Hides the notice until the next action reports something. */
export function dismiss(): void {
  clearTimer();
  paused = false;
  notice.text = "";
  notice.action = null;
}

/** Pauses auto-dismiss while the pointer or keyboard focus is inside the toast. */
export function pauseNotice(): void {
  paused = true;
  clearTimer();
}

/** Resumes auto-dismiss once pointer and keyboard focus leave the toast. */
export function resumeNotice(): void {
  if (!paused) return;
  paused = false;
  schedule();
}

/** Runs an action and reports failures; an error never escapes. */
export async function act<T>(what: string, fn: () => Promise<T>, done?: string, failed?: (err: unknown) => void, action?: NoticeAction): Promise<T | undefined> {
  try {
    const r = await fn();
    if (done) say(done, false, action ?? null);
    return r;
  } catch (err) {
    say(`${what} failed: ${describe(err)}`, true);
    failed?.(err);
    return undefined;
  }
}

/** A failure in words a person can act on. */
export function describe(err: unknown): string {
  if (!(err instanceof ApiError)) return String(err);
  switch (err.code) {
    case "busy":
      return "Another task is running.";
    case "closing":
      return "dotcrate-ui is stopping.";
    case "stale":
      return "The config changed in another tab. Reloaded—try again.";
    case "changed_on_disk":
      return "Manifest changed on disk — your edit was not saved. Click Refresh to reload.";
    default:
      // the server escaped the message (gui.md, Frontend); it is shown as text
      return err.message;
  }
}
