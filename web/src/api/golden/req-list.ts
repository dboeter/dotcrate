// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { ListRequest } from "../types";

export const reqList: ListRequest[] = [
  {
    "revision": 7,
    "runtime": "claude",
    "type": "skills",
    "names": null
  },
  {
    "revision": 7,
    "runtime": "claude",
    "type": "skills",
    "names": []
  },
  {
    "revision": 7,
    "runtime": "claude",
    "type": "skills",
    "names": [
      {
        "ref": "aGk"
      },
      {
        "text": "later"
      }
    ]
  }
];
