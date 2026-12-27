// The client tests (docs/architecture/gui.md, Frontend): client.ts
// against a fake fetch.
import { describe, expect, test } from "vitest";
import { ApiError, Client, parseEvent, reservedPoll, retryDelay } from "../src/api/client";
import type { Fetch } from "../src/api/client";
import type { List, NameItem, Runtime, State } from "../src/api/types";

type Call = { method: string; path: string; body: Record<string, unknown> | undefined; headers: Record<string, string> };
type Handler = (call: Call) => Response | Promise<Response>;

/** A fake dotcrate-ui: a queue of handlers per route, and every call it got. */
class Fake {
  calls: Call[] = [];
  private routes = new Map<string, Handler[]>();
  private last = new Map<string, Handler>();

  on(route: string, ...handlers: Handler[]): this {
    this.routes.set(route, [...(this.routes.get(route) ?? []), ...handlers]);
    return this;
  }

  fetch: Fetch = async (input, init) => {
    const headers = init.headers as Record<string, string>;
    const call: Call = {
      method: init.method ?? "GET",
      path: input.replace(/^\/api/, ""),
      body: init.body ? (JSON.parse(init.body as string) as Record<string, unknown>) : undefined,
      headers,
    };
    this.calls.push(call);
    const route = `${call.method} ${call.path.replace(/\?.*/, "")}`;
    const h = this.routes.get(route)?.shift() ?? this.last.get(route);
    if (h) this.last.set(route, h);
    if (!h) throw new Error(`no handler for ${route}`);
    return h(call);
  };

  paths(): string[] {
    return this.calls.map((c) => `${c.method} ${c.path}`);
  }
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function sse(...events: [number, string, unknown][]): Response {
  const text = events.map(([id, name, data]) => `id: ${id}\nevent: ${name}\ndata: ${JSON.stringify(data)}\n\n`).join("");
  return new Response(text, { status: 200, headers: { "Content-Type": "text/event-stream" } });
}

function deferred<T>(): { promise: Promise<T>; resolve: (v: T) => void } {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

const ref = (s: string) => ({ label: s, ref: btoa(s) });

function stateWith(names: string[], dirty: string[] = []): State {
  const list: List = { mode: "list", names: names.map(ref), exclude: [], preset: "" };
  const runtime: Runtime = { name: "claude", installed: true, types: ["skills"], lists: { skills: list } };
  return {
    planDigest: "test", updates: [], postponed: [], tags: { stale: [], problem: "" },
    configDir: "/c",
    home: "/h",
    components: [],
    runtimes: [runtime],
    records: [],
    findings: [],
    planError: "",
    status: [],
    overrides: [], presets: [],
    sources: [],
    dirty,
    needs: [],
  };
}

const noSleep = { sleeps: [] as number[] };
function client(fake: Fake): Client {
  noSleep.sleeps = [];
  return new Client({
    key: "k",
    fetch: fake.fetch,
    sleep: async (ms) => {
      noSleep.sleeps.push(ms);
    },
  });
}

async function started(fake: Fake, rev = 1, state = stateWith([])): Promise<Client> {
  fake.on("GET /state", () => json({ revision: rev, state }));
  const c = client(fake);
  await c.loadState();
  return c;
}

describe("client", () => {
  test("every request carries the key, and a POST the shown revision", async () => {
    const fake = new Fake().on("POST /discard", () => json({ revision: 2, state: stateWith([]) }));
    const c = await started(fake);
    await c.discard();
    const post = fake.calls.at(-1)!;
    expect(post.headers["X-DotCrate-Key"]).toBe("k");
    expect(post.headers["Content-Type"]).toBe("application/json");
    expect(post.body).toEqual({ revision: 1 });
    expect(c.shown).toBe(2);
  });

  test("a response with a newer revision and no state reloads the state before it settles", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("GET /state", () => json({ revision: 3, state: stateWith(["x"]) }));
    fake.on("GET /file", () => json({ revision: 3, content: "hello" }));
    const file = await c.file(ref("a"));
    expect(file.revision).toBe(3);
    expect(c.shown).toBe(3);
    expect(c.state?.runtimes[0]?.lists.skills?.names.map((n) => n.label)).toEqual(["x"]);
    expect(fake.paths()).toEqual(["GET /state", "GET /file?path=" + btoa("a"), "GET /state"]);
  });

  test("an error with a newer revision reloads the state too", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("GET /state", () => json({ revision: 2, state: stateWith(["y"]) }));
    fake.on("POST /save", () => json({ code: "stale", message: "m", revision: 2 }, 409));
    c.pending = { revision: 1, files: [] };
    await expect(c.save()).rejects.toMatchObject({ code: "stale" });
    expect(c.shown).toBe(2);
  });

  test("tags that changed before their request had its turn are not replaced", async () => {
    const fake = new Fake();
    const tagged = (tags: string[]): State => ({ ...stateWith([]), tags: { stale: [{ id: ref("skills/own/a"), tags }], problem: "" } });
    const c = await started(fake, 1, tagged(["x"]));
    fake.on("POST /discard", () => json({ revision: 2, state: tagged(["x", "theirs"]) }));
    const first = c.discard();
    await expect(c.setTags(ref("skills/own/a"), [], ["x"])).rejects.toMatchObject({ code: "tags_changed" });
    await first;
    expect(fake.paths()).not.toContain("POST /tags");
  });

  test("a state older than the shown one is dropped", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const slow = deferred<Response>();
    fake.on("GET /state", () => slow.promise);
    fake.on("POST /edits/toggle", () => json({ revision: 3, state: stateWith(["new"]) }));
    const load = c.loadState();
    await c.toggle("claude", "skills", ref("new"), true);
    slow.resolve(json({ revision: 2, state: stateWith(["old"]) }));
    await load;
    expect(c.shown).toBe(3);
    expect(c.state?.runtimes[0]?.lists.skills?.names.map((n) => n.label)).toEqual(["new"]);
  });

  test("two quick list edits both survive", async () => {
    const fake = new Fake();
    const c = await started(fake, 1, stateWith(["a"]));
    // the fake applies each list and answers with the next state
    let rev = 1;
    fake.on("POST /edits/list", (call) => {
      const names = (call.body?.names as NameItem[]).map((n) => ("ref" in n ? atob(n.ref) : n.text));
      if (call.body?.revision !== rev) return json({ code: "stale", message: "m", revision: rev }, 409);
      rev++;
      return json({ revision: rev, state: stateWith(names) });
    });
    const add = (name: string) => (s: State) => [...s.runtimes[0]!.lists.skills!.names.map((n) => ({ ref: n.ref })), { text: name }];
    const first = c.setList("claude", "skills", add("b"));
    const second = c.setList("claude", "skills", add("c"));
    await Promise.all([first, second]);
    const posts = fake.calls.filter((x) => x.method === "POST");
    expect(posts.map((p) => p.body?.revision)).toEqual([1, 2]);
    expect(c.state?.runtimes[0]?.lists.skills?.names.map((n) => n.label)).toEqual(["a", "b", "c"]);
  });

  test("a failed edit does not stop the queue", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on(
      "POST /edits/override",
      () => json({ code: "refused", message: "bad name", revision: 1 }, 422),
      () => json({ revision: 2, state: stateWith([]) }),
    );
    const bad = c.setOverride(ref("s/x"), "a b");
    const good = c.setOverride(ref("s/x"), "ab");
    await expect(bad).rejects.toMatchObject({ code: "refused", message: "bad name" });
    await good;
    expect(c.shown).toBe(2);
  });

  test("reconnect asks once, and an answer ends offline", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("GET /state", () => Promise.reject(new TypeError("Failed to fetch")), () => json({ revision: 2, state: stateWith(["x"]) }));
    await expect(c.reconnect()).rejects.toMatchObject({ code: "offline" });
    expect(c.offline).toBe(true);
    expect(fake.calls).toHaveLength(2);
    expect(noSleep.sleeps).toEqual([]);
    await c.reconnect();
    expect(c.offline).toBe(false);
    expect(c.shown).toBe(2);
  });

  test("a reconnect that finds a running job follows it and does not fail", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("GET /state", () => json({ code: "busy", message: "m", revision: 1, jobId: "j1" }, 409), () => json({ revision: 2, state: stateWith([]) }));
    fake.on("GET /jobs/j1/events", () => sse([1, "finished", { jobId: "j1", kind: "run", revision: 2 }]));
    await c.reconnect();
    await c.idle();
    expect(c.finished.run?.revision).toBe(2);
    expect(c.shown).toBe(2);
  });

  test("busy during a reservation whose checks then fail ends in a reload", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("POST /edits/toggle", () => json({ code: "busy", message: "a job runs", revision: 1 }, 409));
    fake.on(
      "GET /jobs/current",
      () => json({ revision: 1, current: { state: "reserved" }, last: {} }),
      () => json({ revision: 1, current: { state: "reserved" }, last: {} }),
      () => json({ revision: 1, current: null, last: {} }),
    );
    fake.on("GET /state", () => json({ revision: 1, state: stateWith(["after"]) }));
    await expect(c.toggle("claude", "skills", ref("x"), true)).rejects.toMatchObject({ code: "busy" });
    await c.idle();
    // busy itself never reloads: the reload comes after the job is gone
    expect(fake.paths().slice(1)).toEqual([
      "POST /edits/toggle",
      "GET /jobs/current",
      "GET /jobs/current",
      "GET /jobs/current",
      "GET /state",
    ]);
    expect(noSleep.sleeps).toEqual([reservedPoll, reservedPoll]);
    expect(c.state?.runtimes[0]?.lists.skills?.names.map((n) => n.label)).toEqual(["after"]);
  });

  test("busy with a running job follows it to its end, then reloads", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("POST /refresh", () => json({ code: "busy", message: "a job runs", revision: 1, jobId: "j7" }, 409));
    fake.on("GET /jobs/j7/events", () =>
      sse(
        [1, "started", { jobId: "j7", kind: "run", verb: "update", cancellable: true }],
        [2, "finished", { kind: "run", revision: 2, error: null, report: { verb: "update", changes: [], findings: [], lines: [], failed: false } }],
      ),
    );
    fake.on("GET /state", () => json({ revision: 2, state: stateWith(["z"]) }));
    await expect(c.refresh()).rejects.toBeInstanceOf(ApiError);
    await c.idle();
    expect(c.finished.run?.report?.verb).toBe("update");
    expect(c.job).toBeNull();
    expect(c.shown).toBe(2);
  });

  test("a GET /pending older than a newer edit response is dropped, and Save sends the revision of the diff on screen", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const slow = deferred<Response>();
    fake.on(
      "GET /pending",
      () => slow.promise,
      () => json({ revision: 2, files: [] }),
    );
    fake.on("POST /edits/toggle", () => json({ revision: 2, state: stateWith(["a"], ["install.yml"]) }));
    fake.on("POST /save", () => json({ revision: 3, state: stateWith(["a"]) }));
    const old = c.loadPending();
    await c.toggle("claude", "skills", ref("a"), true);
    slow.resolve(json({ revision: 1, files: [] }));
    expect(await old).toBeNull();
    expect(c.pending).toBeNull();
    // with no diff on screen there is nothing to save
    await expect(c.save()).rejects.toMatchObject({ code: "bad_request" });
    expect(fake.calls.some((x) => x.path === "/save")).toBe(false);

    await c.loadPending();
    expect(c.pending?.revision).toBe(2);
    await c.save();
    expect(fake.calls.at(-1)?.body).toEqual({ revision: 2 });
    // the diff of revision 2 is not the diff of the saved state
    expect(c.pending).toBeNull();
  });

  test("a reconnect that gets unknown_id after a newer job replaced the followed one falls back to GET /jobs/current", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("POST /jobs/run", () => json({ revision: 1, jobId: "j1" }, 202));
    fake.on(
      "GET /jobs/j1/events",
      // the stream breaks after the first event
      () => sse([1, "started", { jobId: "j1", kind: "run", verb: "update", cancellable: true }]),
      () => json({ code: "unknown_id", message: "no such job", revision: 1 }, 404),
    );
    fake.on("GET /jobs/current", () =>
      json({ revision: 1, current: { state: "running", jobId: "j2", kind: "vet", verb: "", cancellable: false }, last: {} }),
    );
    fake.on("GET /jobs/j2/events", () =>
      sse(
        [1, "started", { jobId: "j2", kind: "vet", verb: "", cancellable: false }],
        [2, "finished", { kind: "vet", revision: 1, error: null, vet: { reviews: [] } }],
      ),
    );
    await c.run("update");
    const reconnect = fake.calls.filter((x) => x.path === "/jobs/j1/events")[1];
    expect(reconnect?.headers["Last-Event-ID"]).toBe("1");
    expect(fake.paths().slice(-2)).toEqual(["GET /jobs/current", "GET /jobs/j2/events"]);
    expect(c.finished.vet?.vet?.reviews).toEqual([]);
    expect(c.job).toBeNull();
  });

  test("a stream that breaks before any new event waits before it connects again", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on(
      "GET /jobs/j1/events",
      () => sse([1, "started", { jobId: "j1", kind: "run", verb: "update", cancellable: true }]),
      () => sse(),
      () => sse([2, "finished", { kind: "run", revision: 1, error: null, report: { verb: "update", changes: [], findings: [], lines: [], failed: false } }]),
    );
    await c.follow("j1");
    const ids = fake.calls.filter((x) => x.path === "/jobs/j1/events").map((x) => x.headers["Last-Event-ID"]);
    expect(ids).toEqual([undefined, "1", "1"]);
    expect(noSleep.sleeps).toEqual([retryDelay]);
  });

  test("the browse result goes when the session re-reads the repository, as in the server", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const browse = { id: "b1", url: "u", gitRef: "main", commit: "c", name: "n", source: "", candidates: [], vendored: [] };
    fake.on("POST /jobs/browse", () => json({ revision: 1, jobId: "j1" }, 202));
    fake.on("GET /jobs/j1/events", () => sse([1, "finished", { kind: "browse", revision: 1, error: null, browse }]));
    fake.on("POST /refresh", () => json({ revision: 2, state: stateWith([]) }));
    await c.browse({ url: "u", gitRef: "" });
    expect(fake.calls.find((x) => x.path === "/jobs/browse")?.body).toEqual({ revision: 1, url: "u" });
    expect(c.finished.browse?.browse?.id).toBe("b1");
    await c.refresh();
    expect(c.finished.browse).toBeUndefined();

    // a finished run drops it too
    fake.on("POST /jobs/browse", () => json({ revision: 2, jobId: "j2" }, 202));
    fake.on("GET /jobs/j2/events", () => sse([1, "finished", { kind: "browse", revision: 2, error: null, browse }]));
    fake.on("POST /jobs/run", () => json({ revision: 2, jobId: "j3" }, 202));
    fake.on("GET /jobs/j3/events", () => sse([1, "finished", { kind: "run", revision: 2, error: null, report: { verb: "check", changes: [], findings: [], lines: [], failed: false } }]));
    await c.browse({ source: ref("acme") });
    expect(fake.calls.find((x) => x.path === "/jobs/browse" && x.body?.source)?.body).toEqual({ revision: 2, source: btoa("acme") });
    expect(c.finished.browse).toBeDefined();
    await c.run("check");
    expect(c.finished.browse).toBeUndefined();
  });

  test("an approval sends only the revision and marks its ID used", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("POST /reviews/r%2F1/approve", () => json({ revision: 2, state: stateWith([]) }));
    await c.approve("r/1");
    expect(fake.calls.at(-1)?.body).toEqual({ revision: 1 });
    expect(c.reviews.get("r/1")).toBe("approved");
    expect(c.shown).toBe(2);
    // an ID the server no longer knows is marked gone
    fake.on("POST /reviews/r2/approve", () => json({ code: "unknown_id", message: "no such review", revision: 2 }, 404));
    await expect(c.approve("r2")).rejects.toMatchObject({ code: "unknown_id" });
    expect(c.reviews.get("r2")).toBe("gone");
  });

  test("a save that never reached the session keeps the browse result", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const browse = { id: "b1", url: "u", gitRef: "main", commit: "c", name: "n", source: "", candidates: [], vendored: [] };
    c.finished.browse = { kind: "browse", revision: 1, error: null, browse };
    fake.on("POST /discard", () => json({ code: "busy", message: "a job runs", revision: 1, jobId: "j1" }, 409));
    fake.on("GET /jobs/j1/events", () => sse([1, "finished", { kind: "vet", revision: 1, error: null, vet: { reviews: [] } }]));
    await expect(c.discard()).rejects.toMatchObject({ code: "busy" });
    await c.idle();
    expect(c.finished.browse).toBeDefined();
    fake.on("POST /discard", () => json({ code: "refused", message: "write failed", revision: 2 }, 422));
    fake.on("GET /state", () => json({ revision: 2, state: stateWith([]) }));
    await expect(c.discard()).rejects.toMatchObject({ code: "refused" });
    expect(c.finished.browse).toBeUndefined();
  });

  test("the followed job keeps its progress lines, also across a reconnect", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const rest = deferred<Response>();
    fake.on("POST /jobs/run", () => json({ revision: 1, jobId: "j1" }, 202));
    fake.on(
      "GET /jobs/j1/events",
      () => sse([1, "started", { jobId: "j1", kind: "run", verb: "install", cancellable: true }], [2, "progress", { line: "fetch" }]),
      () => rest.promise,
    );
    const seen: string[][] = [];
    c.subscribe(() => c.job && seen.push(c.job.progress));
    const run = c.run("install");
    await expect.poll(() => fake.calls.filter((x) => x.path === "/jobs/j1/events").length).toBe(2);
    expect(c.job?.progress).toEqual(["fetch"]);
    rest.resolve(
      sse([3, "progress", { line: "check" }], [4, "finished", { kind: "run", revision: 1, error: null, report: { verb: "install", changes: [], findings: [], lines: [], failed: false } }]),
    );
    await run;
    expect(seen).toContainEqual(["fetch", "check"]);
    expect(c.job).toBeNull();
  });

  test("a job started while the previous job's reload runs is followed too", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const slowState = deferred<Response>();
    fake.on("POST /jobs/run", () => json({ revision: 1, jobId: "j1" }, 202), () => json({ revision: 2, jobId: "j2" }, 202));
    fake.on("GET /jobs/j1/events", () => sse([1, "finished", { kind: "run", revision: 2, error: null, report: { verb: "check", changes: [], findings: [], lines: [], failed: false } }]));
    // the first reload waits; later ones answer at once
    fake.on(
      "GET /state",
      () => slowState.promise,
      () => json({ revision: 2, state: stateWith([]) }),
      () => json({ revision: 3, state: stateWith([]) }),
    );
    fake.on("GET /jobs/j2/events", () => sse([1, "finished", { kind: "run", revision: 3, error: null, report: { verb: "install", changes: [], findings: [], lines: [], failed: false } }]));
    const first = c.run("check");
    // the first job finished; its reload of the state waits
    await expect.poll(() => fake.calls.some((x) => x.path === "/state" && x.method === "GET" && fake.calls.indexOf(x) > 1)).toBe(true);
    expect(c.job).toBeNull();
    const second = c.run("install");
    await expect.poll(() => fake.calls.filter((x) => x.path === "/state").length).toBe(3);
    slowState.resolve(json({ revision: 2, state: stateWith([]) }));
    await Promise.all([first, second]);
    expect(fake.calls.some((x) => x.path === "/jobs/j2/events")).toBe(true);
    expect(c.finished.run?.report?.verb).toBe("install");
    expect(c.shown).toBe(3);
  });

  test("a job ID that arrives while the follower asks which job runs is followed once", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const current = deferred<Response>();
    fake.on("GET /jobs/current", () => current.promise);
    fake.on("GET /jobs/j1/events", () => sse([1, "finished", { kind: "vet", revision: 1, error: null, vet: { reviews: [] } }]));
    const a = c.follow();
    const b = c.follow("j1");
    current.resolve(json({ revision: 1, current: { state: "running", jobId: "j1", kind: "vet", verb: "", cancellable: false }, last: {} }));
    await Promise.all([a, b]);
    expect(fake.calls.filter((x) => x.path === "/jobs/j1/events")).toHaveLength(1);
  });

  test("the ID of the job whose reload runs reuses its follower", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const slowState = deferred<Response>();
    fake.on("GET /jobs/j1/events", () => sse([1, "finished", { kind: "run", revision: 2, error: null, report: { verb: "check", changes: [], findings: [], lines: [], failed: false } }]));
    fake.on("GET /state", () => slowState.promise);
    const a = c.follow("j1");
    await expect.poll(() => fake.calls.filter((x) => x.path === "/state").length).toBe(2);
    // a late busy answer names the job that just finished
    const b = c.follow("j1");
    slowState.resolve(json({ revision: 2, state: stateWith([]) }));
    await Promise.all([a, b]);
    expect(fake.calls.filter((x) => x.path === "/jobs/j1/events")).toHaveLength(1);
  });

  test("a bare 403 asks for a fresh launch URL", async () => {
    const fake = new Fake().on("GET /state", () => new Response(null, { status: 403 }));
    const c = client(fake);
    await expect(c.loadState()).rejects.toMatchObject({ code: "forbidden" });
    expect(c.forbidden).toBe(true);
  });

  test("an approval refused off a terminal is an API error, not a refused page", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("POST /reviews/r1/approve", () => json({ code: "approval_off", message: "no terminal", revision: 1 }, 403));
    await expect(c.approve("r1")).rejects.toMatchObject({ code: "approval_off" });
    expect(c.forbidden).toBe(false);
    // the review was not used, so it is neither approved nor gone
    expect(c.reviews.has("r1")).toBe(false);
  });

  test("closing marks the client and never reloads", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("POST /discard", () => json({ code: "closing", message: "stopping", revision: 5 }, 503));
    await expect(c.discard()).rejects.toMatchObject({ code: "closing" });
    expect(c.closing).toBe(true);
    expect(fake.paths()).toEqual(["GET /state", "POST /discard"]);
  });

  test("start shows the last report of each kind and follows a running job", async () => {
    const fake = new Fake();
    fake.on("GET /state", () => json({ revision: 4, state: stateWith([]) }));
    fake.on("GET /jobs/current", () =>
      json({ revision: 4, current: { state: "running", jobId: "j9", kind: "run", verb: "install", cancellable: false }, last: { run: "j8" } }),
    );
    fake.on("GET /jobs/j8/events", () =>
      sse([1, "finished", { kind: "run", revision: 4, error: { code: "refused", message: "m" }, report: { verb: "check", changes: [], findings: [], lines: ["l"], failed: true } }]),
    );
    const hold = deferred<Response>();
    fake.on("GET /jobs/j9/events", () => hold.promise);
    const c = client(fake);
    await c.start();
    expect(c.finished.run?.error?.code).toBe("refused");
    expect(c.job?.info?.verb).toBe("install");
    expect(c.job?.info?.cancellable).toBe(false);
    hold.resolve(sse([1, "finished", { kind: "run", revision: 4, error: null, report: { verb: "install", changes: [], findings: [], lines: [], failed: false } }]));
    await c.idle();
    expect(c.finished.run?.report?.verb).toBe("install");
    expect(c.ready).toBe(true);
  });

  test("install.yml edits keep the cached browse result; setRef drops it", async () => {
    const fake = new Fake();
    const c = await started(fake);
    c.finished.browse = { kind: "browse", revision: 1, error: null };
    fake.on("POST /edits/toggle", () => json({ revision: 2, state: stateWith([]) }));
    fake.on("POST /edits/ref", () => json({ revision: 3, state: stateWith([]) }));
    await c.toggle("claude", "skills", { label: "a", ref: "YQ" }, false);
    expect(c.finished.browse).toBeDefined();
    await c.setRef({ label: "src", ref: "c3Jj" }, "v2");
    expect(c.finished.browse).toBeUndefined();
  });

  test("two rapid unchecks on an all list switch the second to an empty list cleanly", async () => {
    const base = stateWith([]);
    const makeState = (aIncluded: boolean, bIncluded: boolean, mode: "all" | "list") => ({
      ...base,
      runtimes: [{ name: "claude", installed: true, types: ["skills"], lists: { skills: { mode, names: [], exclude: [], preset: "" } } }],
      components: [
        { type: "skills", origin: "own", name: "a", key: { label: "own/a", ref: "a" }, installed: { label: "a", ref: "YQ" }, preview: { label: "p", ref: "p" }, runtimes: { claude: aIncluded ? "included" : "excluded" } },
        { type: "skills", origin: "own", name: "b", key: { label: "own/b", ref: "b" }, installed: { label: "b", ref: "Yg" }, preview: { label: "p", ref: "p" }, runtimes: { claude: bIncluded ? "included" : "excluded" } },
      ],
    });
    const fake = new Fake()
      .on("GET /state", () => json({ revision: 1, state: makeState(true, true, "all") }))
      .on("POST /edits/toggle", () => json({ revision: 2, state: makeState(false, true, "all") }))
      .on("POST /edits/list", () => json({ revision: 3, state: makeState(false, false, "list") }));
    const c = client(fake);
    await c.loadState();
    // Fire both unchecks synchronously without awaiting the first.
    const p1 = c.toggleSelection("claude", "skills", { label: "a", ref: "YQ" }, false);
    const p2 = c.toggleSelection("claude", "skills", { label: "b", ref: "Yg" }, false);
    await Promise.all([p1, p2]);
    expect(fake.paths()).toEqual(["GET /state", "POST /edits/toggle", "POST /edits/list"]);
    expect(fake.calls[2]?.body).toEqual({ revision: 2, runtime: "claude", type: "skills", names: [] });
  });
});

describe("parseEvent", () => {
  test("reads id, event and data", () => {
    expect(parseEvent('id: 3\nevent: finished\ndata: {"a":1}')).toEqual({ id: 3, name: "finished", data: '{"a":1}' });
  });
  test("skips a block without an id", () => {
    expect(parseEvent(": comment")).toBeNull();
  });
});

describe("component updates", () => {
  test("checking a source reloads the candidate state without running update", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("POST /jobs/check-updates", () => json({ revision: 1, jobId: "check" }, 202));
    fake.on("GET /jobs/check/events", () => sse([1, "finished", { kind: "updates", revision: 2, error: null, updates: { updates: [] } }]));
    fake.on("GET /state", () => json({ revision: 2, state: stateWith(["new"]) }));
    await c.checkUpdates(ref("src-a"));
    expect(fake.calls.find(call => call.method === "POST")?.body).toEqual({ revision: 1, sources: [ref("src-a").ref] });
    expect(c.shown).toBe(2);
    expect(c.finished.updates?.updates?.updates).toEqual([]);
    expect(c.finished.run).toBeUndefined();
  });

  test("marking a candidate uses a separate route from approving current files", async () => {
    const fake = new Fake();
    const c = await started(fake);
    fake.on("POST /reviews/a%2Fb/mark-reviewed", () => json({ revision: 2, state: stateWith([]) }));
    fake.on("POST /updates/c%2Fd/discard", () => json({ revision: 3, state: stateWith([]) }));
    await c.markReviewed("a/b");
    await c.discardUpdate("c/d");
    expect(c.reviews.size).toBe(0);
    expect(fake.calls.filter(call => call.method === "POST").map(call => call.body)).toEqual([{ revision: 1 }, { revision: 2 }]);
  });

  test("an intervening refresh does not substitute a newer digest for the displayed plan", async () => {
    const fake = new Fake();
    const c = await started(fake);
    const digest = c.state!.planDigest;
    fake.on("POST /refresh", () => json({ revision: 2, state: { ...stateWith([]), planDigest: "changed" } }));
    fake.on("POST /jobs/run", () => json({ revision: 2, code: "plan_changed", message: "Preview again" }, 409));
    await c.refresh();
    await expect(c.run("install", digest)).rejects.toMatchObject({ code: "plan_changed" });
    expect(fake.calls.at(-1)?.body).toEqual({ revision: 2, verb: "install", planDigest: digest });
  });
});
