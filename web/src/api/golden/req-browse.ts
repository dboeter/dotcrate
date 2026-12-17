// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { BrowseRequest } from "../types";

export const reqBrowse: BrowseRequest[] = [
  {
    "revision": 7,
    "url": "https://example.com/a.git",
    "gitRef": "main"
  },
  {
    "revision": 7,
    "source": "c3JjLWE"
  }
];
