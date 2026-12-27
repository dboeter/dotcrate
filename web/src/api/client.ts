// The one way the page talks to dotcrate-ui (docs/architecture/gui.md, Frontend).
//
// The client keeps the *shown* revision: the revision of the state the
// page shows. Every POST but a cancel sends it, so the server refuses a
// change made from an older page (409 stale). A response that is newer
// than the shown state and carries no state makes the client load the
// state again before the call settles; a state older than the shown one
// is dropped. A busy answer instead makes the client follow the job that
// holds the session, and load the state when that job is gone.

import type {
  AdoptResponse,
  BackupsResponse,
  ComponentType,
  DiffResponse,
  ErrorCode,
  ErrorResponse,
  FileResponse,
  Finished,
  HistoryResponse,
  JobInfo,
  JobKind,
  JobStarted,
  JobsResponse,
  NameItem,
  PlanAddResponse,
  Progress,
  PendingResponse,
  Ref,
  RestoreResponse,
  SearchResponse,
  State,
  StateResponse,
  Verb,
  UpdateComponent,
  UpdateReviewResponse,
} from "./types";

export type Fetch = (input: string, init: RequestInit) => Promise<Response>;

/** An error answer of the API, or a refusal of the page itself. */
export class ApiError extends Error {
  constructor(
    /** The API's code; "forbidden" for a bare 403 (gui.md, Local security), "offline" when no answer came. */
    readonly code: ErrorCode | "forbidden" | "offline",
    message: string,
    readonly revision?: number,
    readonly jobId?: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

/** The job the page follows: running, or replaying to its end. */
export interface FollowedJob {
  jobId: string;
  /** Null until the "started" event or GET /jobs/current names it. */
  info: JobInfo | null;
  /** True after the page asked to cancel it. */
  canceling: boolean;
  /** The progress lines so far: the phases that started. */
  progress: string[];
}

export interface ClientOptions {
  /** The X-DotCrate-Key secret (gui.md, Local security). */
  key: string;
  fetch?: Fetch;
  sleep?: (ms: number) => Promise<void>;
}

/** How long the client waits between two looks at a reserved job. */
export const reservedPoll = 250;
/** How long the client waits before it connects again after no answer. */
export const retryDelay = 1000;

type Event = { id: number; name: string; data: string };
type StreamEnd = { end: "finished" } | { end: "gone" } | { end: "broken"; last: number };

export class Client {
  /** The revision of the state the page shows; 0 before the first. */
  shown = 0;
  state: State | null = null;
  /** The pending diff on screen; only ever of the shown revision. */
  pending: PendingResponse | null = null;
  job: FollowedJob | null = null;
  /** The last finished job of each kind. */
  finished: Partial<Record<JobKind, Finished>> = {};
  /** True once start() has loaded state, replayed last jobs, and checked current jobs. */
  ready = false;
  /** True while a job start request is queued or in flight before follow() picks it up. */
  startingJob = false;
  /**
   * Review IDs this page used: "approved", or "gone" when the server no
   * longer knew the ID (another tab used it, or the page was reloaded
   * after the approval). Each ID works once.
   */
  reviews = new Map<string, "approved" | "gone">();
  /** A bare 403: the page needs a fresh launch URL. */
  forbidden = false;
  closing = false;
  offline = false;

  private readonly key: string;
  private readonly doFetch: Fetch;
  private readonly sleep: (ms: number) => Promise<void>;
  private queue: Promise<unknown> = Promise.resolve();
  private follower: Promise<void> | null = null;
  /** The job the follower is on; undefined while it asks which job runs. */
  private followingId: string | undefined;
  /** True once the follower is done with its job and only reloads the state. */
  private followEnding = false;
  private readonly listeners = new Set<() => void>();

  constructor(opts: ClientOptions) {
    this.key = opts.key;
    this.doFetch = opts.fetch ?? ((input, init) => fetch(input, init));
    this.sleep = opts.sleep ?? ((ms) => new Promise((resolve) => setTimeout(resolve, ms)));
  }

  /** Calls fn after every change of the fields above. */
  subscribe(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private emit(): void {
    for (const fn of this.listeners) fn();
  }

  /** Whether a read of revision rev may be shown next to the state. */
  isShown(rev: number): boolean {
    return rev === this.shown;
  }

  /** Resolves when the client follows no job. */
  async idle(): Promise<void> {
    while (this.follower) await this.follower;
  }

  // --- transport ---

  private async send(method: string, path: string, body?: unknown, headers: Record<string, string> = {}, signal?: AbortSignal): Promise<Response> {
    const h: Record<string, string> = { "X-DotCrate-Key": this.key, ...headers };
    if (body !== undefined) h["Content-Type"] = "application/json";
    try {
      const res = await this.doFetch("/api" + path, {
        method,
        headers: h,
        body: body === undefined ? undefined : JSON.stringify(body),
        credentials: "same-origin",
        cache: "no-store",
        signal,
      });
      if (this.offline) {
        this.offline = false;
        this.emit();
      }
      return res;
    } catch (err) {
      // given up by the page, which says nothing about the server
      if (signal?.aborted) throw err;
      this.offline = true;
      this.emit();
      throw new ApiError("offline", `dotcrate-ui does not answer: ${String(err)}`);
    }
  }

  /** Reads a JSON answer; a bare 403 marks the page forbidden. */
  private async read(res: Response): Promise<unknown> {
    const text = await res.text();
    if (res.status === 403 && !(res.headers.get("Content-Type") ?? "").startsWith("application/json")) {
      this.forbidden = true;
      this.emit();
      throw new ApiError("forbidden", "dotcrate-ui refused this page: open a fresh launch URL from the terminal");
    }
    try {
      return JSON.parse(text);
    } catch {
      throw new ApiError("internal", `dotcrate-ui sent an answer that is not JSON (HTTP ${res.status})`);
    }
  }

  private async call<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    const res = await this.send(method, path, body, {}, signal);
    const data = (await this.read(res)) as { revision: number; state?: State };
    if (res.ok) {
      if (data.state) this.applyState(data.revision, data.state);
      else if (data.revision > this.shown) await this.reload();
      return data as T;
    }
    const e = data as unknown as ErrorResponse;
    const err = new ApiError(e.code, e.message, e.revision, e.jobId);
    if (e.code === "busy") {
      // a reload would get the same answer: follow the job instead
      void this.follow(e.jobId).catch(() => undefined);
    } else if (e.code === "closing") {
      this.closing = true;
      this.emit();
    } else if (e.revision > this.shown) {
      await this.reload();
    }
    throw err;
  }

  private applyState(rev: number, state: State): void {
    if (rev < this.shown) return;
    this.shown = rev;
    this.state = state;
    if (this.pending && this.pending.revision !== rev) this.pending = null;
    this.emit();
  }

  /** Loads the state; an error leaves the shown state as it is. */
  private async reload(): Promise<void> {
    try {
      await this.loadState();
    } catch (err) {
      if (!(err instanceof ApiError)) throw err;
    }
  }

  /**
   * Sends one POST after the ones before it have settled. The path and body
   * are built when its turn comes, from the state shown then, so a quick
   * second change neither gets "stale" for the first nor drops it.
   */
  private post<T>(path: string | ((state: State) => string), build: (state: State) => object = () => ({})): Promise<T> {
    const run = () => {
      if (!this.state) throw new ApiError("bad_request", "the page has no state yet");
      const p = typeof path === "function" ? path(this.state) : path;
      return this.call<T>("POST", p, { revision: this.shown, ...build(this.state) });
    };
    const p = this.queue.then(run, run);
    this.queue = p.catch(() => undefined);
    return p;
  }

  // --- reads ---

  loadState(): Promise<StateResponse> {
    return this.call<StateResponse>("GET", "/state");
  }

  /** Asks once more after no answer. "busy" is an answer too: call() then follows the job. */
  async reconnect(): Promise<void> {
    try {
      await this.loadState();
    } catch (err) {
      if (!(err instanceof ApiError) || err.code !== "busy") throw err;
    }
  }

  /** Loads the pending diff; it is kept only when it is of the shown revision. */
  async loadPending(): Promise<PendingResponse | null> {
    const p = await this.call<PendingResponse>("GET", "/pending");
    if (!this.isShown(p.revision)) return null;
    this.pending = p;
    this.emit();
    return p;
  }

  file(path: Ref): Promise<FileResponse> {
    return this.call("GET", "/file?path=" + path.ref);
  }

  /**
   * Finds text in the names, descriptions and files of the components.
   * An abort ends the search in the server too, and rejects with the
   * signal's reason instead of an ApiError.
   */
  search(query: string, signal?: AbortSignal): Promise<SearchResponse> {
    return this.call("GET", `/search?${new URLSearchParams({ q: query })}`, undefined, signal);
  }

  diff(dest: Ref): Promise<DiffResponse> {
    return this.call("GET", "/diff?dest=" + dest.ref);
  }

  backups(dest: Ref): Promise<BackupsResponse> {
    return this.call("GET", "/backups?dest=" + dest.ref);
  }

  backupDiff(dest: Ref, gen: Ref): Promise<DiffResponse> {
    return this.call("GET", `/backup-diff?dest=${dest.ref}&gen=${gen.ref}`);
  }

  upstreamDiff(source: Ref, file?: Ref): Promise<DiffResponse> {
    return this.call("GET", `/upstream-diff?source=${source.ref}` + (file ? `&file=${file.ref}` : ""));
  }

  history(source: Ref): Promise<HistoryResponse> {
    return this.call("GET", "/history?source=" + source.ref);
  }

  jobsCurrent(): Promise<JobsResponse> {
    return this.call("GET", "/jobs/current");
  }

  // --- manifest edits (saved immediately on the server) ---
  // Edits to install.yml keep any open browse result alive; setRef edits
  // sources.yml, so it drops the browse result just like save/refresh.

  toggle(runtime: string, type: ComponentType, installed: Ref, on: boolean): Promise<StateResponse> {
    return this.post("/edits/toggle", () => ({ runtime, type, installed: installed.ref, on }));
  }

  /**
   * Toggles a component, or clears the runtime's list to [] when unchecking
   * the last selected component on an "all" list. Decided inside the request
   * queue against the live state so rapid clicks never race.
   */
  toggleSelection(runtime: string, type: ComponentType, installed: Ref, on: boolean): Promise<StateResponse> {
    const lastInAll = (s: State): boolean => {
      if (on) return false;
      const rt = s.runtimes.find((r) => r.name === runtime);
      if (rt?.lists[type]?.mode !== "all") return false;
      const selected = s.components.filter((c) => c.type === type && c.runtimes[runtime] === "included").length;
      return selected <= 1;
    };
    return this.post(
      (s) => (lastInAll(s) ? "/edits/list" : "/edits/toggle"),
      (s) => (lastInAll(s) ? { runtime, type, names: [] } : { runtime, type, installed: installed.ref, on }),
    );
  }

  /** names: null drops the key; [] writes an empty list. */
  setList(runtime: string, type: ComponentType, names: (state: State) => NameItem[] | null): Promise<StateResponse> {
    return this.post("/edits/list", (s) => ({ runtime, type, names: names(s) }));
  }

  setExclude(runtime: string, type: ComponentType, names: (state: State) => NameItem[]): Promise<StateResponse> {
    return this.post("/edits/exclude", (s) => ({ runtime, type, names: names(s) }));
  }

  /** Makes the preset the runtime's skills; "" gives the runtime its own copy of the list it uses. */
  usePreset(runtime: string, preset: string): Promise<StateResponse> {
    return this.post("/edits/preset", () => ({ runtime, preset }));
  }

  /** Gives a runtime that uses a preset its own copy of the list with this one change: both or neither is saved. */
  toggleOwn(runtime: string, type: ComponentType, installed: Ref, on: boolean): Promise<StateResponse> {
    return this.post("/edits/toggle", () => ({ runtime, type, installed: installed.ref, on, ownList: true }));
  }

  /** Changes the preset, so every runtime that uses it. */
  togglePreset(preset: string, installed: Ref, on: boolean): Promise<StateResponse> {
    return this.post("/edits/preset-toggle", () => ({ preset, installed: installed.ref, on }));
  }

  /** An empty installed name removes the override. */
  setOverride(key: Ref, installed: string): Promise<StateResponse> {
    return this.post("/edits/override", () => ({ key: key.ref, installed }));
  }

  /**
   * Replaces a component's tags. They are no part of the config's manifests.
   * `shown` is what the person edited: when the state has other tags by the
   * time the request's turn comes, nothing is sent.
   */
  setTags(id: Ref, tags: string[], shown: string[]): Promise<StateResponse> {
    return this.post("/tags", (s) => {
      const now = s.components.find((c) => c.tagId.ref === id.ref)?.tags ?? s.tags.stale.find((e) => e.id.ref === id.ref)?.tags ?? [];
      if (now.join() !== shown.join()) throw new ApiError("tags_changed", "the tags of this component changed since they were shown, so nothing was saved");
      return { id: id.ref, tags };
    });
  }

  setRef(source: Ref, gitRef: string): Promise<StateResponse> {
    return this.rereads(this.post("/edits/ref", () => ({ source: source.ref, gitRef })));
  }

  /** Saves exactly the changes of the pending diff on screen. */
  save(): Promise<StateResponse> {
    return this.rereads(
      this.post("/save", () => {
        if (!this.pending) throw new ApiError("bad_request", "show the pending edits before you save them");
        return { revision: this.pending.revision };
      }),
    );
  }

  discard(): Promise<StateResponse> {
    return this.rereads(this.post("/discard"));
  }

  refresh(): Promise<StateResponse> {
    return this.rereads(this.post("/refresh"));
  }

  /**
   * The server drops its browse result whenever the session re-reads
   * the repository (gui.md, One session); the page drops its copy then too. A failed
   * call can have re-read it as well.
   */
  private async rereads<T>(p: Promise<T>): Promise<T> {
    try {
      const r = await p;
      this.dropBrowse();
      return r;
    } catch (err) {
      // these answers never reached the session, so the server kept it
      const kept = ["busy", "closing", "stale", "bad_request", "forbidden", "offline"];
      if (!(err instanceof ApiError) || !kept.includes(err.code)) this.dropBrowse();
      throw err;
    }
  }

  private dropBrowse(): void {
    if (this.finished.browse) {
      delete this.finished.browse;
      this.emit();
    }
  }

  adopt(dest: Ref): Promise<AdoptResponse> {
    return this.post("/adopt", () => ({ dest: dest.ref }));
  }

  restore(dest: Ref, generation: Ref): Promise<RestoreResponse> {
    return this.post("/restore", () => ({ dest: dest.ref, generation: generation.ref }));
  }

  // --- jobs ---

  /** Starts a verb and follows it to its end. */
  run(verb: Verb, planDigest?: string): Promise<void> {
    return this.startJob("/jobs/run", () => ({ verb, planDigest }));
  }

  checkUpdates(source?: Ref) {
    return this.startJob("/jobs/check-updates", () => ({ sources: source ? [source.ref] : [] }));
  }

  /** Checks a postponed source again, so its update can be reviewed. */
  resumeUpdate(source: Ref) {
    return this.startJob("/jobs/check-updates", () => ({ sources: [source.ref], resume: true }));
  }

  /** Stages exactly a revision the history names; nothing in the config changes. */
  stageRevision(source: Ref, id: string) {
    return this.startJob("/jobs/stage-revision", () => ({ source: source.ref, id }));
  }

  /** Puts a staged update off; the source history keeps the reason. */
  postponeUpdate(id: string, note: string) {
    return this.post<StateResponse>(`/updates/${encodeURIComponent(id)}/postpone`, () => ({ note }));
  }

  reviewUpdate(id: string, component: UpdateComponent) {
    return this.post<UpdateReviewResponse>(`/updates/${encodeURIComponent(id)}/review`, () => ({
      key: component.key.ref, type: component.type,
    }));
  }

  markReviewed(id: string) {
    return this.post<StateResponse>(`/reviews/${encodeURIComponent(id)}/mark-reviewed`);
  }

  discardUpdate(id: string) {
    return this.post<StateResponse>(`/updates/${encodeURIComponent(id)}/discard`);
  }

  applyUpdate(id: string, note: string) {
    return this.startJob("/jobs/apply-update", () => ({ update: id, note }));
  }

  /** Browses a typed URL and git ref, or a declared source. */
  browse(target: { url: string; gitRef: string } | { source: Ref }): Promise<void> {
    if ("source" in target) return this.startJob("/jobs/browse", () => ({ source: target.source.ref }));
    return this.startJob("/jobs/browse", () => (target.gitRef ? { url: target.url, gitRef: target.gitRef } : { url: target.url }));
  }

  /** What an add of the picked candidate paths would do; writes nothing. */
  planAdd(browseId: string, name: string, paths: Ref[]): Promise<PlanAddResponse> {
    return this.post(`/browse/${encodeURIComponent(browseId)}/plan`, () => ({ name, paths: paths.map((p) => p.ref) }));
  }

  add(browseId: string, name: string, paths: Ref[]): Promise<void> {
    return this.startJob("/jobs/add", () => ({ browse: browseId, name, paths: paths.map((p) => p.ref) }));
  }

  /** Reviews one vendored component, or without a key every pending one. */
  vet(key?: Ref): Promise<void> {
    return this.startJob("/jobs/vet", () => (key ? { key: key.ref } : {}));
  }

  /** Approves the review Vet issued under id. */
  async approve(id: string): Promise<StateResponse> {
    try {
      const st = await this.post<StateResponse>(`/reviews/${encodeURIComponent(id)}/approve`);
      this.reviews.set(id, "approved");
      return st;
    } catch (err) {
      if (err instanceof ApiError && err.code === "unknown_id") this.reviews.set(id, "gone");
      throw err;
    } finally {
      this.emit();
    }
  }

  private async startJob(path: string, build: () => object): Promise<void> {
    this.startingJob = true;
    this.emit();
    let followPromise: Promise<void>;
    try {
      const started = await this.post<JobStarted>(path, build);
      followPromise = this.follow(started.jobId);
    } finally {
      this.startingJob = false;
      this.emit();
    }
    await followPromise;
  }

  /** Asks the server to cancel a job. Not queued: it must not wait behind an edit. */
  async cancel(jobId: string): Promise<void> {
    if (this.job?.jobId === jobId) {
      this.job.canceling = true;
      this.emit();
    }
    await this.call("POST", `/jobs/${encodeURIComponent(jobId)}/cancel`, {});
  }

  /**
   * Loads what the page shows at start: the state, a running job, and
   * the last finished job of each kind.
   */
  async start(): Promise<void> {
    try {
      await this.reload();
      let jobs: JobsResponse;
      try {
        jobs = await this.jobsCurrent();
      } catch (err) {
        if (err instanceof ApiError) return;
        throw err;
      }
      for (const id of Object.values(jobs.last)) {
        if (id) await this.replay(id);
      }
      const cur = jobs.current;
      if (cur?.state === "running" && !this.follower) {
        this.job = { jobId: cur.jobId, info: { jobId: cur.jobId, kind: cur.kind, verb: cur.verb, cancellable: cur.cancellable }, canceling: false, progress: [] };
        this.emit();
      }
      if (cur) void this.follow(cur.state === "running" ? cur.jobId : undefined).catch(() => undefined);
    } finally {
      this.ready = true;
      this.emit();
    }
  }

  /** Records the result of a finished job from its kept events. */
  private async replay(id: string): Promise<void> {
    try {
      await this.stream(id, 0, (ev) => {
        if (ev.name === "finished") {
          const f = JSON.parse(ev.data) as Finished;
          this.finished[f.kind] = f;
          this.emit();
        }
      });
    } catch (err) {
      if (!(err instanceof ApiError)) throw err;
    }
  }

  /**
   * Follows a job to its end and then loads the state when the job
   * changed it. Without an ID it follows what GET /jobs/current names:
   * a running job, a reserved one (polled until it runs or is gone), or
   * none, which means the state can be loaded again.
   */
  follow(jobId?: string): Promise<void> {
    // A job that started while the follower is on another job, or is
    // done with its job and only reloads the state, is followed once
    // that follower ends. A follower that still asks which job runs
    // finds this one itself.
    if (this.follower && jobId && (this.followEnding || this.followingId !== undefined) && this.followingId !== jobId) {
      return this.follower.then(() => this.follow(jobId));
    }
    if (!this.follower) {
      this.follower = this.followLoop(jobId).finally(() => {
        this.follower = null;
        this.emit();
      });
    }
    return this.follower;
  }

  private async followLoop(jobId?: string): Promise<void> {
    let id = jobId;
    this.followingId = id;
    this.followEnding = false;
    let last = 0;
    for (;;) {
      if (this.forbidden || this.closing) return;
      try {
        if (!id) {
          const jobs = await this.jobsCurrent();
          const cur = jobs.current;
          if (!cur) {
            this.followEnding = true;
            this.job = null;
            this.emit();
            await this.reload();
            return;
          }
          if (cur.state === "reserved") {
            await this.sleep(reservedPoll);
            continue;
          }
          id = cur.jobId;
          this.followingId = id;
          last = 0;
          this.job = { jobId: id, info: { jobId: cur.jobId, kind: cur.kind, verb: cur.verb, cancellable: cur.cancellable }, canceling: false, progress: [] };
          this.emit();
        }
        if (this.job?.jobId !== id) {
          this.job = { jobId: id, info: null, canceling: false, progress: [] };
          this.emit();
        }
        const end = await this.stream(id, last, (ev) => this.onEvent(ev));
        if (end.end === "finished") return;
        if (end.end === "gone") {
          // a newer job of its kind replaced it: ask again what runs
          id = undefined;
          this.followingId = undefined;
          this.job = null;
          this.emit();
          continue;
        }
        // a stream that broke before any new event waits, so a server
        // that keeps closing it is not called in a tight loop
        if (end.last === last) await this.sleep(retryDelay);
        last = end.last;
      } catch (err) {
        if (!(err instanceof ApiError)) throw err;
        if (err.code !== "offline") {
          // forbidden, closing, or an answer the page cannot act on
          this.job = null;
          return;
        }
        await this.sleep(retryDelay);
      }
    }
  }

  private async onEvent(ev: Event): Promise<void> {
    if (ev.name === "started") {
      const info = JSON.parse(ev.data) as JobInfo;
      if (this.job?.jobId === info.jobId) this.job.info = info;
      this.emit();
    } else if (ev.name === "progress") {
      const p = JSON.parse(ev.data) as Progress;
      if (this.job) this.job.progress = [...this.job.progress, p.line];
      this.emit();
    } else if (ev.name === "finished") {
      this.followEnding = true;
      const f = JSON.parse(ev.data) as Finished;
      // a run or add re-reads the repository, which drops the browse
      // result in the server (gui.md, One session)
      if (f.kind === "run" || f.kind === "add") delete this.finished.browse;
      this.finished[f.kind] = f;
      this.job = null;
      this.emit();
      if (f.revision > this.shown) await this.reload();
    }
  }

  /**
   * Reads a job's events after event number `after`. It ends with
   * "finished", with "gone" when the server no longer knows the job, or
   * with "broken" and the last event number when the stream stopped
   * early.
   */
  private async stream(id: string, after: number, onEvent: (ev: Event) => void | Promise<void>): Promise<StreamEnd> {
    const headers: Record<string, string> = after > 0 ? { "Last-Event-ID": String(after) } : {};
    const res = await this.send("GET", `/jobs/${encodeURIComponent(id)}/events`, undefined, headers);
    if (!res.ok) {
      const data = (await this.read(res)) as ErrorResponse;
      if (data.code === "unknown_id") return { end: "gone" };
      throw new ApiError(data.code, data.message, data.revision, data.jobId);
    }
    let last = after;
    if (!res.body) return { end: "broken", last };
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
    let buf = "";
    try {
      for (;;) {
        let chunk: ReadableStreamReadResult<string>;
        try {
          chunk = await reader.read();
        } catch {
          return { end: "broken", last };
        }
        if (chunk.done) return { end: "broken", last };
        buf += chunk.value;
        let cut: number;
        while ((cut = buf.indexOf("\n\n")) >= 0) {
          const ev = parseEvent(buf.slice(0, cut));
          buf = buf.slice(cut + 2);
          if (!ev) continue;
          last = ev.id;
          await onEvent(ev);
          if (ev.name === "finished") return { end: "finished" };
        }
      }
    } finally {
      void reader.cancel().catch(() => undefined);
    }
  }
}

/** Parses one text/event-stream block of id, event and data lines. */
export function parseEvent(block: string): Event | null {
  let id = 0;
  let name = "message";
  const data: string[] = [];
  for (const line of block.split("\n")) {
    const colon = line.indexOf(":");
    if (colon <= 0) continue;
    const field = line.slice(0, colon);
    const value = line.slice(colon + 1).replace(/^ /, "");
    if (field === "id") id = Number(value);
    else if (field === "event") name = value;
    else if (field === "data") data.push(value);
  }
  if (!id) return null;
  return { id, name, data: data.join("\n") };
}
