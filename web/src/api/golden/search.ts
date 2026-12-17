// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { SearchResponse } from "../types";

export const search: SearchResponse = {
  "revision": 7,
  "query": "hello",
  "hits": [
    {
      "id": "skills/own/hello",
      "type": "skills",
      "origin": "own",
      "name": "hello",
      "installed": "hi",
      "matches": [
        {
          "field": "name",
          "file": "",
          "path": null,
          "line": 0,
          "excerpt": "hello"
        },
        {
          "field": "description",
          "file": "SKILL.md",
          "path": {
            "label": "/home/u/.config/dotcrate/skills/hello/SKILL.md",
            "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL3NraWxscy9oZWxsby9TS0lMTC5tZA"
          },
          "line": 3,
          "excerpt": "Say hello."
        },
        {
          "field": "text",
          "file": "docs/a.md",
          "path": {
            "label": "/home/u/.config/dotcrate/skills/hello/docs/a.md",
            "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL3NraWxscy9oZWxsby9kb2NzL2EubWQ"
          },
          "line": 12,
          "excerpt": "Hello again"
        }
      ],
      "more": true
    }
  ],
  "truncated": true,
  "skipped": {
    "binary": 1,
    "large": 2,
    "nonRegular": 3,
    "unreadable": 4,
    "outside": 5
  }
};
