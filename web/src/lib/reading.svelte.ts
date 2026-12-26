import { SvelteSet } from "svelte/reactivity";
import type { FileDiff, Review } from "../api/types";
import { foldedAtFirst } from "./difflines";
import { plural } from "./session";

/** Which files of a comparison are closed, and which nobody has opened yet. */
export class Folds {
  readonly shut: SvelteSet<string>;
  readonly unread: SvelteSet<string>;

  constructor(files: FileDiff[]) {
    const closed = foldedAtFirst(files);
    this.shut = new SvelteSet(closed);
    this.unread = new SvelteSet(closed);
  }

  flip(path: string): void {
    if (this.shut.delete(path)) this.unread.delete(path);
    else this.shut.add(path);
  }

  openAll(): void {
    this.shut.clear();
    this.unread.clear();
  }
}

/**
 * How far a person is with one review. An approval stands for all of its
 * files, so the end of the page counts only when each file has been open,
 * and only in the comparison with what that person approved before.
 */
export class ReadingState {
  /** Whether to compare with the files in the config instead of the last approved ones. */
  current = $state(false);
  /** Whether the end was on screen, with everything before it open. */
  ended = $state(false);
  private readonly sinceApproval: Folds;
  private readonly sinceConfig: Folds;

  constructor(readonly review: Review) {
    this.sinceApproval = new Folds(review.files);
    this.sinceConfig = new Folds(review.current);
  }

  get files(): FileDiff[] {
    return this.current ? this.review.current : this.review.files;
  }
  get folds(): Folds {
    return this.current ? this.sinceConfig : this.sinceApproval;
  }

  /** Whether the page holds everything there is to read. */
  get whole(): boolean {
    return !this.current && this.folds.unread.size === 0;
  }

  /** What the reader has to do before the approval. */
  get hint(): string {
    if (this.ended) return "";
    if (this.current) return "This comparison can leave out lines you never approved. Clear the box above the files to go on.";
    const closed = this.folds.unread.size;
    if (closed) return `${plural(closed, "file")} ${closed === 1 ? "is" : "are"} still closed.`;
    return "Read to the end to approve.";
  }
}
