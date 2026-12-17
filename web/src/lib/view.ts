import type { Client, FollowedJob } from "../api/client";
import type { Finished, JobKind, State } from "../api/types";

/** A snapshot of what the client holds, which the page renders. */
export interface View {
  shown: number;
  state: State | null;
  job: FollowedJob | null;
  ready: boolean;
  startingJob: boolean;
  finished: Partial<Record<JobKind, Finished>>;
  /** The review IDs this page used, and how. */
  reviews: ReadonlyMap<string, "approved" | "gone">;
  forbidden: boolean;
  closing: boolean;
  offline: boolean;
}

export function viewOf(c: Client): View {
  return {
    shown: c.shown,
    state: c.state,
    job: c.job ? { ...c.job } : null,
    ready: c.ready,
    startingJob: c.startingJob,
    finished: { ...c.finished },
    reviews: new Map(c.reviews),
    forbidden: c.forbidden,
    closing: c.closing,
    offline: c.offline,
  };
}
