// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { ToggleRequest } from "../types";

export const reqToggle: ToggleRequest[] = [
  {
    "revision": 7,
    "runtime": "claude",
    "type": "skills",
    "installed": "aGk",
    "on": true
  },
  {
    "revision": 7,
    "runtime": "codex",
    "type": "skills",
    "installed": "aGk",
    "on": false,
    "ownList": true
  }
];
