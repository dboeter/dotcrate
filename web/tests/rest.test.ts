import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Rest, settle } from "../src/lib/rest.svelte";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

test("rests for a moment, counted from the last thing that came on screen", () => {
  const rest = new Rest();
  expect(rest.on).toBe(false);
  rest.start();
  vi.advanceTimersByTime(settle - 1);
  rest.start();
  vi.advanceTimersByTime(settle - 1);
  expect(rest.on).toBe(true);
  vi.advanceTimersByTime(1);
  expect(rest.on).toBe(false);
});

test("does the work of one click, however long it takes, and rests after it", async () => {
  const rest = new Rest();
  const work = vi.fn(() => new Promise<void>((resolve) => setTimeout(resolve, settle * 5)));
  const first = rest.once(work);
  await vi.advanceTimersByTimeAsync(settle * 2);
  await rest.once(work);
  await vi.advanceTimersByTimeAsync(settle * 3);
  await first;
  await rest.once(work);
  expect(work).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(settle);
  void rest.once(work);
  expect(work).toHaveBeenCalledTimes(2);
});

test("ends the rest after work that fails", async () => {
  const rest = new Rest();
  await expect(rest.once(() => Promise.reject(new Error("no")))).rejects.toThrow("no");
  vi.advanceTimersByTime(settle);
  expect(rest.on).toBe(false);
});
