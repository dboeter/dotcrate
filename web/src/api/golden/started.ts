// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { JobInfo } from "../types";

export const started: JobInfo[] = [
  {
    "jobId": "j7",
    "kind": "run",
    "verb": "update",
    "cancellable": true
  },
  {
    "jobId": "j7",
    "kind": "run",
    "verb": "check",
    "cancellable": false
  },
  {
    "jobId": "j7",
    "kind": "run",
    "verb": "install",
    "cancellable": true
  },
  {
    "jobId": "j7",
    "kind": "run",
    "verb": "uninstall",
    "cancellable": false
  },
  {
    "jobId": "j7",
    "kind": "add",
    "verb": "",
    "cancellable": true
  },
  {
    "jobId": "j7",
    "kind": "browse",
    "verb": "",
    "cancellable": true
  },
  {
    "jobId": "j7",
    "kind": "vet",
    "verb": "",
    "cancellable": false
  },
  {
    "jobId": "j7",
    "kind": "run",
    "verb": "apply-update",
    "cancellable": true
  },
  {
    "jobId": "j7",
    "kind": "updates",
    "verb": "",
    "cancellable": true
  }
];
