// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { PlanAddResponse } from "../types";

export const planAdd: PlanAddResponse = {
  "revision": 7,
  "lines": [
    {
      "path": "skills/x",
      "source": "src-a",
      "extends": true
    },
    {
      "path": "skills/y",
      "source": "a-2",
      "extends": false
    }
  ]
};
