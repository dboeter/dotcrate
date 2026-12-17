// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { RunRequest } from "../types";

export const reqRun: RunRequest[] = [
  {
    "revision": 7,
    "verb": "update"
  },
  {
    "revision": 7,
    "verb": "check"
  },
  {
    "revision": 7,
    "verb": "install"
  },
  {
    "revision": 7,
    "verb": "uninstall"
  },
  {
    "revision": 7,
    "verb": "update",
    "source": "c3JjLWE"
  },
  {
    "revision": 7,
    "verb": "install",
    "planDigest": "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
  }
];
