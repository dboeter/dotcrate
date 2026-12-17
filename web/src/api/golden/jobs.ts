// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { JobsResponse } from "../types";

export const jobs: JobsResponse[] = [
  {
    "revision": 7,
    "current": null,
    "last": {}
  },
  {
    "revision": 7,
    "current": {
      "state": "reserved"
    },
    "last": {
      "run": "j6"
    }
  },
  {
    "revision": 7,
    "current": {
      "state": "running",
      "jobId": "j7",
      "kind": "run",
      "verb": "update",
      "cancellable": true
    },
    "last": {
      "add": "j5",
      "browse": "j4",
      "run": "j6",
      "vet": "j3"
    }
  }
];
