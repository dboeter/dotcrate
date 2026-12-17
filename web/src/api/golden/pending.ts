// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { PendingResponse } from "../types";

export const pending: PendingResponse = {
  "revision": 7,
  "files": [
    {
      "path": "a.md",
      "change": "changed",
      "binary": false,
      "lines": [
        {
          "op": " ",
          "text": "same",
          "eol": "lf",
          "oldLine": 1,
          "newLine": 1
        },
        {
          "op": "-",
          "text": "old",
          "eol": "crlf",
          "oldLine": 2,
          "newLine": 0
        },
        {
          "op": "+",
          "text": "new",
          "eol": "none",
          "oldLine": 0,
          "newLine": 2
        }
      ],
      "oldSize": 0,
      "newSize": 0,
      "oldSha256": "",
      "newSha256": ""
    }
  ]
};
