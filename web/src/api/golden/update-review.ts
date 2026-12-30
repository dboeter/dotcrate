// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { UpdateReviewResponse } from "../types";

export const updateReview: UpdateReviewResponse = {
  "revision": 7,
  "review": {
    "id": "r2",
    "key": {
      "label": "src-a/x",
      "ref": "c3JjLWEveA"
    },
    "type": "skills",
    "source": "src-a",
    "digest": "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
    "base": "20261101T120000Z_0123456789ab",
    "baseLabel": "approved snapshot 20261101T120000Z_0123456789ab",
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
    ],
    "findings": [
      {
        "gate": "frontmatter",
        "level": "error",
        "path": {
          "label": "skills/hello/SKILL.md",
          "ref": "c2tpbGxzL2hlbGxvL1NLSUxMLm1k"
        },
        "message": "no description\\nadd one",
        "unselected": false
      },
      {
        "gate": "plan",
        "level": "warning",
        "path": null,
        "message": "nothing is selected",
        "unselected": false
      },
      {
        "gate": "junk",
        "level": "error",
        "path": {
          "label": "upstream/src-b/skills/x/node_modules",
          "ref": "dXBzdHJlYW0vc3JjLWIvc2tpbGxzL3gvbm9kZV9tb2R1bGVz"
        },
        "message": "junk directory",
        "unselected": true
      },
      {
        "gate": "vetted",
        "level": "warning",
        "path": {
          "label": "upstream/src-a/skills/x",
          "ref": "dXBzdHJlYW0vc3JjLWEvc2tpbGxzL3g"
        },
        "message": "no approval",
        "unselected": false
      }
    ],
    "approved": false,
    "refused": "",
    "destinations": [
      "claude",
      "codex"
    ],
    "update": "u1",
    "current": [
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
    ],
    "currentPin": "1111111111111111111111111111111111111111",
    "proposedPin": "2222222222222222222222222222222222222222"
  }
};
