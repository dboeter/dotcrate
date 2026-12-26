import { SvelteSet } from "svelte/reactivity";
import type { FileDiff, Review } from "../api/types";
import { foldedAtFirst } from "./difflines";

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

/** What one review shows: which comparison, and which of its files are closed. */
export class ReadingState {
  /** Whether to compare with the files in the config instead of the last approved ones. */
  current = $state(false);
  /** Whether it has been on screen long enough for a click to be about it. */
  settled = $state(false);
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
}
