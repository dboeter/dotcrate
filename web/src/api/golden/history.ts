// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { HistoryResponse } from "../types";

export const history: HistoryResponse[] = [
  {
    "revision": 7,
    "source": {
      "label": "src-a",
      "ref": "c3JjLWE"
    },
    "entries": [
      {
        "id": "h6",
        "at": "2026-12-12T09:30:00Z",
        "kind": "return",
        "outcome": "applied",
        "gitRef": "main",
        "gitRefFrom": "v1",
        "from": [
          {
            "path": "src-a",
            "sha": "3333333333333333333333333333333333333333"
          }
        ],
        "to": [
          {
            "path": "src-a",
            "sha": "2222222222222222222222222222222222222222"
          }
        ],
        "proposed": [
          {
            "path": "src-a",
            "sha": "2222222222222222222222222222222222222222"
          }
        ],
        "components": [],
        "note": "",
        "error": ""
      },
      {
        "id": "h5",
        "at": "2026-12-12T09:30:00Z",
        "kind": "postpone",
        "outcome": "",
        "gitRef": "main",
        "gitRefFrom": "",
        "from": [
          {
            "path": "src-a",
            "sha": "2222222222222222222222222222222222222222"
          }
        ],
        "to": [],
        "proposed": [
          {
            "path": "src-a",
            "sha": "3333333333333333333333333333333333333333"
          }
        ],
        "components": [],
        "note": "later",
        "error": ""
      },
      {
        "id": "h4",
        "at": "2026-12-12T09:30:00Z",
        "kind": "fetch",
        "outcome": "failed",
        "gitRef": "main",
        "gitRefFrom": "",
        "from": [
          {
            "path": "src-a",
            "sha": "2222222222222222222222222222222222222222"
          }
        ],
        "to": [
          {
            "path": "src-a",
            "sha": "2222222222222222222222222222222222222222"
          }
        ],
        "proposed": [],
        "components": [],
        "note": "",
        "error": "vendir sync\nexit status 1"
      },
      {
        "id": "h3",
        "at": "2026-12-12T09:30:00Z",
        "kind": "update",
        "outcome": "partial",
        "gitRef": "main",
        "gitRefFrom": "",
        "from": [
          {
            "path": "src-a",
            "sha": "1111111111111111111111111111111111111111"
          }
        ],
        "to": [
          {
            "path": "src-a",
            "sha": "2222222222222222222222222222222222222222"
          }
        ],
        "proposed": [
          {
            "path": "src-a",
            "sha": "2222222222222222222222222222222222222222"
          }
        ],
        "components": [
          {
            "id": "skills/src-a/x",
            "change": "changed",
            "approved": true
          },
          {
            "id": "skills/src-a/y",
            "change": "added",
            "approved": false
          },
          {
            "id": "hooks/src-a/z",
            "change": "removed",
            "approved": false
          }
        ],
        "note": "needed for\ngo 1.27",
        "error": "disk full"
      },
      {
        "id": "h1",
        "at": "2026-12-12T09:30:00Z",
        "kind": "add",
        "outcome": "applied",
        "gitRef": "main",
        "gitRefFrom": "",
        "from": [],
        "to": [
          {
            "path": "src-a",
            "sha": "1111111111111111111111111111111111111111"
          }
        ],
        "proposed": [],
        "components": [],
        "note": "",
        "error": ""
      }
    ],
    "revisions": [
      {
        "id": "h3.to",
        "pins": [
          {
            "path": "src-a",
            "sha": "2222222222222222222222222222222222222222"
          }
        ],
        "since": "2026-12-12T09:30:00Z",
        "until": "",
        "note": "needed for\ngo 1.27",
        "current": true
      },
      {
        "id": "h3.from",
        "pins": [
          {
            "path": "src-a",
            "sha": "1111111111111111111111111111111111111111"
          }
        ],
        "since": "2026-12-12T09:30:00Z",
        "until": "2026-12-12T09:30:00Z",
        "note": "",
        "current": false
      }
    ],
    "untracked": true,
    "unreadable": 2,
    "problem": "open x.jsonl\npermission denied"
  },
  {
    "revision": 7,
    "source": {
      "label": "src-b",
      "ref": "c3JjLWI"
    },
    "entries": [],
    "revisions": [],
    "untracked": false,
    "unreadable": 0,
    "problem": ""
  }
];
