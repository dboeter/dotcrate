import { ApiError, type Client } from "../api/client";
import type { SearchResponse } from "../api/types";

/** How long the typing must rest before a search starts. */
export const searchDelay = 250;

type Searcher = Pick<Client, "search" | "idle">;

/**
 * The search behind the Components screen. At most one request is open:
 * a new wish cancels the one before it, and an answer to anything but
 * the last wish is dropped. Searching reads only; it changes no state
 * of the client or the session.
 */
export class LibrarySearch {
  /** The last answer to the text now asked for. It stays while the same
   *  text is searched again, so the list does not jump on every edit. */
  result = $state.raw<SearchResponse | null>(null);
  /** True while an answer is still to come. */
  pending = $state(false);
  /** Why the last search failed. */
  error = $state("");

  private asked = "";
  private revision = -1;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private request: AbortController | null = null;

  constructor(private readonly client: Searcher) {}

  /**
   * Asks for the matches of text in the config as of revision. The same
   * wish again changes nothing, so a failure stays until retry.
   */
  want(text: string, revision: number): void {
    const query = text.trim();
    if (query === this.asked && revision === this.revision) return;
    this.start(query, revision);
  }

  /** Searches again after a failure. */
  retry(): void {
    this.start(this.asked, this.revision);
  }

  private start(query: string, revision: number): void {
    this.stop();
    if (query !== this.asked) this.result = null;
    this.asked = query;
    this.revision = revision;
    this.error = "";
    this.pending = !!query;
    if (query) this.later(query);
  }

  /** Cancels what is still under way; the same wish then asks again. */
  stop(): void {
    if (this.pending) this.revision = -1;
    if (this.timer !== null) clearTimeout(this.timer);
    this.timer = null;
    this.request?.abort();
    this.request = null;
  }

  private later(query: string): void {
    this.timer = setTimeout(() => void this.run(query), searchDelay);
  }

  private async run(query: string): Promise<void> {
    this.timer = null;
    const request = new AbortController();
    this.request = request;
    try {
      const found = await this.client.search(query, request.signal);
      if (request.signal.aborted) return;
      this.result = found;
      this.revision = found.revision;
    } catch (err) {
      if (request.signal.aborted) return;
      if (err instanceof ApiError && err.code === "busy") {
        // a job holds the session: search once it is gone
        await this.client.idle();
        if (!request.signal.aborted) this.later(query);
        return;
      }
      this.error = err instanceof Error ? err.message : String(err);
    }
    this.pending = false;
  }
}
