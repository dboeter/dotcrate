import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { ACTION_TTL, SUCCESS_TTL, dismiss, notice, pauseNotice, resumeNotice, say } from "../src/lib/notice.svelte";

describe("notice", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    dismiss();
  });

  afterEach(() => {
    dismiss();
    vi.useRealTimers();
  });

  test("auto-dismisses plain success notices after SUCCESS_TTL", () => {
    say("Reloaded config.");
    expect(notice.text).toBe("Reloaded config.");
    vi.advanceTimersByTime(SUCCESS_TTL - 1);
    expect(notice.text).toBe("Reloaded config.");
    vi.advanceTimersByTime(1);
    expect(notice.text).toBe("");
  });

  test("keeps success notices with an action until ACTION_TTL", () => {
    say("Installed.", false, { label: "View report", run: () => undefined });
    vi.advanceTimersByTime(SUCCESS_TTL);
    expect(notice.text).toBe("Installed.");
    vi.advanceTimersByTime(ACTION_TTL - SUCCESS_TTL);
    expect(notice.text).toBe("");
    expect(notice.action).toBeNull();
  });

  test("pauses while hovered or focused and resumes on leave", () => {
    say("Approved src/a.");
    vi.advanceTimersByTime(2000);
    pauseNotice();
    vi.advanceTimersByTime(SUCCESS_TTL * 3);
    expect(notice.text).toBe("Approved src/a.");
    resumeNotice();
    vi.advanceTimersByTime(SUCCESS_TTL - 1);
    expect(notice.text).toBe("Approved src/a.");
    vi.advanceTimersByTime(1);
    expect(notice.text).toBe("");
  });

  test("never auto-dismisses error notices", () => {
    say("Install failed: blocked", true);
    vi.advanceTimersByTime(ACTION_TTL * 10);
    expect(notice.text).toBe("Install failed: blocked");
    expect(notice.error).toBe(true);
  });
});
