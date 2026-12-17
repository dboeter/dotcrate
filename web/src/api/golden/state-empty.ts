// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { StateResponse } from "../types";

export const stateEmpty: StateResponse = {
  "revision": 1,
  "state": {
    "configDir": "",
    "home": "",
    "components": [],
    "runtimes": [],
    "records": [],
    "findings": [],
    "planError": "",
    "status": [],
    "overrides": [],
    "presets": [],
    "sources": [],
    "dirty": [],
    "needs": [],
    "planDigest": "",
    "updates": [],
    "postponed": [],
    "tags": {
      "stale": [],
      "problem": ""
    }
  }
};
