// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { DiffResponse } from "../types";

export const diff: DiffResponse = {
  "revision": 7,
  "old": "installed",
  "new": "rendered",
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
    },
    {
      "path": "b.md",
      "change": "added",
      "binary": false,
      "lines": [
        {
          "op": "+",
          "text": "b",
          "eol": "lf",
          "oldLine": 0,
          "newLine": 1
        }
      ],
      "oldSize": 0,
      "newSize": 0,
      "oldSha256": "",
      "newSha256": ""
    },
    {
      "path": "c.md",
      "change": "removed",
      "binary": false,
      "lines": [
        {
          "op": "-",
          "text": "c",
          "eol": "lf",
          "oldLine": 1,
          "newLine": 0
        }
      ],
      "oldSize": 0,
      "newSize": 0,
      "oldSha256": "",
      "newSha256": ""
    },
    {
      "path": "d.md",
      "change": "unchanged",
      "binary": false,
      "lines": [
        {
          "op": " ",
          "text": "d",
          "eol": "lf",
          "oldLine": 1,
          "newLine": 1
        }
      ],
      "oldSize": 0,
      "newSize": 0,
      "oldSha256": "",
      "newSha256": ""
    },
    {
      "path": "e.png",
      "change": "changed",
      "binary": true,
      "lines": [],
      "oldSize": 10,
      "newSize": 12,
      "oldSha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      "newSha256": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
    },
    {
      "path": "f.bin",
      "change": "changed",
      "binary": false,
      "lines": [
        {
          "op": "-",
          "text": "was text",
          "eol": "lf",
          "oldLine": 1,
          "newLine": 0
        }
      ],
      "oldSize": 0,
      "newSize": 4,
      "oldSha256": "",
      "newSha256": "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
    }
  ]
};
