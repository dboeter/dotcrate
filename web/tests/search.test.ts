// The search behind the Components screen (docs/architecture/gui.md,
// Frontend): the client call, the one-request rule, and the helpers
// that word a result.
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { ApiError, Client } from "../src/api/client";
import type { Component, SearchResponse, State } from "../src/api/types";
import { aroundLine, markParts, overridesApply, sameNames, skippedText } from "../src/lib/library";
import { LibrarySearch, searchDelay } from "../src/lib/search.svelte";

const none = { binary: 0, large: 0, nonRegular: 0, unreadable: 0, outside: 0 };
const answer = (query: string, revision = 1): SearchResponse => ({ revision, query, hits: [], truncated: false, skipped: none });

/** A client whose searches the test answers by hand. */
class Manual {
  calls: { query: string; signal: AbortSignal; resolve: (r: SearchResponse) => void; reject: (e: unknown) => void }[] = [];
  free: () => void = () => undefined;
  search = (query: string, signal?: AbortSignal) =>
    new Promise<SearchResponse>((resolve, reject) => this.calls.push({ query, signal: signal!, resolve, reject }));
  idle = () => new Promise<void>((resolve) => (this.free = resolve));
}

describe("LibrarySearch", () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());
  const rest = () => vi.advanceTimersByTimeAsync(searchDelay);

  test("waits until the typing rests, and sends the trimmed text once", async () => {
    const c = new Manual();
    const s = new LibrarySearch(c);
    s.want("n", 1);
    await vi.advanceTimersByTimeAsync(searchDelay - 1);
    s.want(" needle ", 1);
    await vi.advanceTimersByTimeAsync(searchDelay - 1);
    expect(c.calls).toHaveLength(0);
    expect(s.pending).toBe(true);
    await rest();
    expect(c.calls.map((x) => x.query)).toEqual(["needle"]);
    c.calls[0]!.resolve(answer("needle"));
    await rest();
    expect(s.pending).toBe(false);
    expect(s.result?.query).toBe("needle");
    // nothing new to ask
    s.want("needle", 1);
    await rest();
    expect(c.calls).toHaveLength(1);
  });

  test("a new text cancels the open search and drops its late answer", async () => {
    const c = new Manual();
    const s = new LibrarySearch(c);
    s.want("old", 1);
    await rest();
    s.want("new", 1);
    expect(c.calls[0]!.signal.aborted).toBe(true);
    await rest();
    c.calls[1]!.resolve(answer("new"));
    await rest();
    c.calls[0]!.resolve(answer("old"));
    await rest();
    expect(s.result?.query).toBe("new");
  });

  test("an empty text and stop cancel the open search", async () => {
    const c = new Manual();
    const s = new LibrarySearch(c);
    s.want("x", 1);
    await rest();
    s.want("", 1);
    expect(c.calls[0]!.signal.aborted).toBe(true);
    expect(s.pending).toBe(false);
    s.want("x", 1);
    s.stop();
    await rest();
    expect(c.calls).toHaveLength(1);
  });

  test("a search stopped before its answer is asked again by the same wish; an answered one is not", async () => {
    const c = new Manual();
    const s = new LibrarySearch(c);
    s.want("needle", 1);
    await rest();
    s.stop();
    s.want("needle", 1);
    await rest();
    expect(c.calls).toHaveLength(2);
    c.calls[1]!.resolve(answer("needle"));
    await rest();
    s.stop();
    s.want("needle", 1);
    await rest();
    expect(c.calls).toHaveLength(2);
    expect(s.result?.query).toBe("needle");
  });

  test("a new revision searches again and keeps the old answer on screen meanwhile", async () => {
    const c = new Manual();
    const s = new LibrarySearch(c);
    s.want("x", 1);
    await rest();
    c.calls[0]!.resolve(answer("x", 1));
    await rest();
    s.want("x", 2);
    expect(s.result?.revision).toBe(1);
    expect(s.pending).toBe(true);
    await rest();
    c.calls[1]!.resolve(answer("x", 2));
    await rest();
    expect(s.result?.revision).toBe(2);
  });

  test("a busy server is asked again when its job is gone", async () => {
    const c = new Manual();
    const s = new LibrarySearch(c);
    s.want("x", 1);
    await rest();
    c.calls[0]!.reject(new ApiError("busy", "a job runs"));
    await rest();
    expect(c.calls).toHaveLength(1);
    expect(s.pending).toBe(true);
    expect(s.error).toBe("");
    c.free();
    await rest();
    expect(c.calls).toHaveLength(2);
  });

  test("a failure is shown, and can be retried", async () => {
    const c = new Manual();
    const s = new LibrarySearch(c);
    s.want("x", 1);
    await rest();
    c.calls[0]!.reject(new ApiError("refused", "too long"));
    await rest();
    expect(s.error).toBe("too long");
    expect(s.pending).toBe(false);
    // an event of the client that changes neither text nor revision
    s.want("x", 1);
    await rest();
    expect(s.error).toBe("too long");
    expect(c.calls).toHaveLength(1);
    s.retry();
    expect(s.error).toBe("");
    await rest();
    c.calls[1]!.resolve(answer("x"));
    await rest();
    expect(s.result?.query).toBe("x");
  });
});

describe("client.search", () => {
  test("sends the text encoded, and an abort does not mark the server offline", async () => {
    let url = "";
    const c = new Client({
      key: "k",
      fetch: (input, init) => {
        url = input;
        return new Promise((_, reject) => init.signal!.addEventListener("abort", () => reject(new DOMException("gone", "AbortError"))));
      },
    });
    const abort = new AbortController();
    const p = c.search("a&b é+c", abort.signal);
    abort.abort();
    await expect(p).rejects.toMatchObject({ name: "AbortError" });
    expect(new URL(url, "http://x").searchParams.get("q")).toBe("a&b é+c");
    expect(c.offline).toBe(false);
  });
});

const component = (type: string, origin: string, name: string, installed = name): Component => ({
  id: `${type}/${origin}/${name}`, type, origin, name, description: "", installed: { label: installed, ref: btoa(installed) },
  key: { label: `${origin}/${name}`, ref: "" }, preview: { label: "", ref: "" }, vendored: origin !== "own",
  source: origin === "own" ? "" : origin, pins: [], approval: "own", refused: "", digest: "", selected: false, update: "", runtimes: {}, tags: [], tagId: { label: "", ref: "" },
});

describe("wording of a result", () => {
  test("marks every match literally and without regard to case", () => {
    expect(markParts("A.b a.B axb", "a.b").map((p) => [p.text, p.match])).toEqual([["A.b", true], [" ", false], ["a.B", true], [" axb", false]]);
    expect(markParts("(x) [y] \\u202e", "\\u202e").filter((p) => p.match)).toHaveLength(1);
    expect(markParts("text", "")).toEqual([{ text: "text", match: false }]);
  });

  test("cuts a file around a line, also the last one and one that is gone", () => {
    expect(aroundLine("a\nb\nc", 2)).toEqual({ before: "a\n", line: "b", after: "\nc" });
    expect(aroundLine("a\nb", 2)).toEqual({ before: "a\n", line: "b", after: "" });
    expect(aroundLine("a\nb", 9)).toEqual({ before: "a\n", line: "b", after: "" });
  });

  test("tells a clash of installed names from a shared shipped name, within one type", () => {
    const own = component("skills", "own", "x");
    const clash = component("skills", "a", "x");
    const renamed = component("skills", "b", "x", "x-b");
    const agent = component("agents", "a", "x");
    const names = sameNames([own, clash, renamed, agent]);
    expect(names(own)).toEqual({ clash: [clash], namesake: [renamed] });
    expect(names(renamed)).toEqual({ clash: [], namesake: [own, clash] });
    expect(names(agent)).toEqual({ clash: [], namesake: [] });
  });

  test("knows the installed names only when every override applies", () => {
    const key = { label: "a/x", ref: "YS94" };
    const state = (installed: string, ...overrides: State["overrides"]) =>
      ({ components: [{ ...component("skills", "a", "x", installed), key }], overrides }) as unknown as State;
    expect(overridesApply(state("x"))).toBe(true);
    expect(overridesApply(state("y", { key, installed: "y" }))).toBe(true);
    expect(overridesApply(state("x", { key, installed: "y" }))).toBe(false);
    expect(overridesApply(state("x", { key: { label: "a/gone", ref: "gone" }, installed: "z" }))).toBe(false);
  });

  test("names what was skipped, and nothing when all was read", () => {
    expect(skippedText(none)).toBe("");
    expect(skippedText({ ...none, binary: 2, nonRegular: 1, outside: 1 })).toBe(
      "3 items not searched: 2 binary, 1 links or special files. 1 component with files outside the config searched by name only.",
    );
  });
});
