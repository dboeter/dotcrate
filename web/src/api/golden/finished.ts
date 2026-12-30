// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { Finished } from "../types";

export const finished: Finished[] = [
  {
    "kind": "run",
    "revision": 8,
    "error": null,
    "report": {
      "verb": "install",
      "changes": [
        {
          "kind": "pin",
          "path": "upstream/src-a/skills",
          "old": "0123456789ab",
          "new": "ba9876543210",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": null
        },
        {
          "kind": "added",
          "path": "upstream/src-a/skills/x/SKILL.md",
          "old": "",
          "new": "h2",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/x/SKILL.md",
            "ref": "c2tpbGxzL3gvU0tJTEwubWQ"
          }
        },
        {
          "kind": "changed",
          "path": "upstream/src-a/skills/y/SKILL.md",
          "old": "h1",
          "new": "h2",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/y/SKILL.md",
            "ref": "c2tpbGxzL3kvU0tJTEwubWQ"
          }
        },
        {
          "kind": "removed",
          "path": "upstream/src-a/skills/z/SKILL.md",
          "old": "h1",
          "new": "",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/z/SKILL.md",
            "ref": "c2tpbGxzL3ovU0tJTEwubWQ"
          }
        },
        {
          "kind": "no-snapshot",
          "path": "upstream/src-b",
          "old": "",
          "new": "",
          "source": {
            "label": "src-b",
            "ref": "c3JjLWI"
          },
          "file": null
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
      "lines": [
        "DRIFTED /home/u/.claude/agents/scout.md left in place (backed up)"
      ],
      "failed": false,
      "unrecorded": "open x.jsonl\npermission denied"
    }
  },
  {
    "kind": "run",
    "revision": 8,
    "error": {
      "code": "refused",
      "message": "vendir failed\nexit status 1"
    },
    "report": {
      "verb": "install",
      "changes": [
        {
          "kind": "pin",
          "path": "upstream/src-a/skills",
          "old": "0123456789ab",
          "new": "ba9876543210",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": null
        },
        {
          "kind": "added",
          "path": "upstream/src-a/skills/x/SKILL.md",
          "old": "",
          "new": "h2",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/x/SKILL.md",
            "ref": "c2tpbGxzL3gvU0tJTEwubWQ"
          }
        },
        {
          "kind": "changed",
          "path": "upstream/src-a/skills/y/SKILL.md",
          "old": "h1",
          "new": "h2",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/y/SKILL.md",
            "ref": "c2tpbGxzL3kvU0tJTEwubWQ"
          }
        },
        {
          "kind": "removed",
          "path": "upstream/src-a/skills/z/SKILL.md",
          "old": "h1",
          "new": "",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/z/SKILL.md",
            "ref": "c2tpbGxzL3ovU0tJTEwubWQ"
          }
        },
        {
          "kind": "no-snapshot",
          "path": "upstream/src-b",
          "old": "",
          "new": "",
          "source": {
            "label": "src-b",
            "ref": "c3JjLWI"
          },
          "file": null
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
      "lines": [
        "DRIFTED /home/u/.claude/agents/scout.md left in place (backed up)"
      ],
      "failed": true,
      "unrecorded": "open x.jsonl\npermission denied"
    }
  },
  {
    "kind": "add",
    "revision": 8,
    "error": null,
    "report": {
      "verb": "install",
      "changes": [
        {
          "kind": "pin",
          "path": "upstream/src-a/skills",
          "old": "0123456789ab",
          "new": "ba9876543210",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": null
        },
        {
          "kind": "added",
          "path": "upstream/src-a/skills/x/SKILL.md",
          "old": "",
          "new": "h2",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/x/SKILL.md",
            "ref": "c2tpbGxzL3gvU0tJTEwubWQ"
          }
        },
        {
          "kind": "changed",
          "path": "upstream/src-a/skills/y/SKILL.md",
          "old": "h1",
          "new": "h2",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/y/SKILL.md",
            "ref": "c2tpbGxzL3kvU0tJTEwubWQ"
          }
        },
        {
          "kind": "removed",
          "path": "upstream/src-a/skills/z/SKILL.md",
          "old": "h1",
          "new": "",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "file": {
            "label": "skills/z/SKILL.md",
            "ref": "c2tpbGxzL3ovU0tJTEwubWQ"
          }
        },
        {
          "kind": "no-snapshot",
          "path": "upstream/src-b",
          "old": "",
          "new": "",
          "source": {
            "label": "src-b",
            "ref": "c3JjLWI"
          },
          "file": null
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
      "lines": [
        "DRIFTED /home/u/.claude/agents/scout.md left in place (backed up)"
      ],
      "failed": false,
      "unrecorded": "open x.jsonl\npermission denied"
    }
  },
  {
    "kind": "browse",
    "revision": 7,
    "error": null,
    "browse": {
      "id": "b3",
      "url": "https://example.com/a.git",
      "gitRef": "main",
      "commit": "0123456789abcdef0123456789abcdef01234567",
      "name": "a-2",
      "source": "src-a",
      "candidates": [
        {
          "type": "skills",
          "name": "x",
          "path": {
            "label": "skills/x",
            "ref": "c2tpbGxzL3g"
          },
          "description": "Does x.\nAnd more.",
          "preview": "---\nname: x\n---\nDo x.\n",
          "problem": "no SKILL.md",
          "vendored": "src-a"
        }
      ],
      "vendored": [
        "src-a"
      ]
    }
  },
  {
    "kind": "browse",
    "revision": 7,
    "error": {
      "code": "canceled",
      "message": "context canceled"
    }
  },
  {
    "kind": "vet",
    "revision": 7,
    "error": null,
    "vet": {
      "reviews": [
        {
          "id": "r1",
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
          "approved": true,
          "refused": "a file is a symlink\\nit can never be approved",
          "destinations": [
            "claude",
            "codex"
          ],
          "update": "",
          "current": [],
          "currentPin": "",
          "proposedPin": ""
        }
      ]
    }
  },
  {
    "kind": "vet",
    "revision": 7,
    "error": null,
    "vet": {
      "reviews": []
    }
  },
  {
    "kind": "updates",
    "revision": 8,
    "error": null,
    "updates": {
      "updates": [
        {
          "id": "u1",
          "source": {
            "label": "src-a",
            "ref": "c3JjLWE"
          },
          "result": "available",
          "checkedAt": "2026-12-12T09:30:00Z",
          "error": "",
          "stale": true,
          "gitRef": "main",
          "currentPins": [
            {
              "path": "src-a/skills",
              "sha": "1111111111111111111111111111111111111111"
            }
          ],
          "proposedPins": [
            {
              "path": "src-a/skills",
              "sha": "2222222222222222222222222222222222222222"
            }
          ],
          "pinOnly": true,
          "postponed": false,
          "returning": false,
          "components": [
            {
              "id": "skills/src-a/x",
              "key": {
                "label": "src-a/x",
                "ref": "c3JjLWEveA"
              },
              "type": "skills",
              "name": "x",
              "change": "changed",
              "selected": true,
              "destinations": [
                "claude",
                "codex"
              ],
              "currentDigest": "sha256-v1:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
              "proposedDigest": "sha256-v1:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
              "approval": "needs-review",
              "refused": "",
              "findings": [
                {
                  "gate": "structural",
                  "level": "error",
                  "path": {
                    "label": "skills/x/SKILL.md",
                    "ref": "c2tpbGxzL3gvU0tJTEwubWQ"
                  },
                  "message": "no description",
                  "unselected": false
                }
              ]
            },
            {
              "id": "skills/src-a/y",
              "key": {
                "label": "src-a/y",
                "ref": "c3JjLWEveQ"
              },
              "type": "skills",
              "name": "y",
              "change": "changed",
              "selected": true,
              "destinations": [
                "claude"
              ],
              "currentDigest": "sha256-v1:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
              "proposedDigest": "sha256-v1:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
              "approval": "reviewed",
              "refused": "",
              "findings": []
            },
            {
              "id": "skills/src-a/n",
              "key": {
                "label": "src-a/n",
                "ref": "c3JjLWEvbg"
              },
              "type": "skills",
              "name": "n",
              "change": "added",
              "selected": false,
              "destinations": [],
              "currentDigest": "",
              "proposedDigest": "sha256-v1:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
              "approval": "approved",
              "refused": "",
              "findings": []
            },
            {
              "id": "skills/src-a/o",
              "key": {
                "label": "src-a/o",
                "ref": "c3JjLWEvbw"
              },
              "type": "skills",
              "name": "o",
              "change": "removed",
              "selected": false,
              "destinations": [],
              "currentDigest": "sha256-v1:9999999999999999999999999999999999999999999999999999999999999999",
              "proposedDigest": "",
              "approval": "not-needed",
              "refused": "",
              "findings": []
            },
            {
              "id": "hooks/src-a/h",
              "key": {
                "label": "src-a/h",
                "ref": "c3JjLWEvaA"
              },
              "type": "hooks",
              "name": "h",
              "change": "added",
              "selected": true,
              "destinations": [
                "claude"
              ],
              "currentDigest": "",
              "proposedDigest": "",
              "approval": "refused",
              "refused": "run.sh is not a regular file\\na vendored component must be plain files",
              "findings": []
            }
          ],
          "blockers": [
            "src-a/x (skills) needs review",
            "src-a/x (skills) fails a check"
          ],
          "ready": false
        },
        {
          "id": "",
          "source": {
            "label": "src-b",
            "ref": "c3JjLWI"
          },
          "result": "unchanged",
          "checkedAt": "2026-12-12T09:30:00Z",
          "error": "",
          "stale": false,
          "gitRef": "",
          "currentPins": [],
          "proposedPins": [],
          "pinOnly": false,
          "postponed": false,
          "returning": false,
          "components": [],
          "blockers": [],
          "ready": false
        },
        {
          "id": "",
          "source": {
            "label": "src-c",
            "ref": "c3JjLWM"
          },
          "result": "failed",
          "checkedAt": "2026-12-12T09:30:00Z",
          "error": "git fetch: exit status 128\nrepository not found",
          "stale": false,
          "gitRef": "",
          "currentPins": [],
          "proposedPins": [],
          "pinOnly": false,
          "postponed": false,
          "returning": false,
          "components": [],
          "blockers": [],
          "ready": false
        },
        {
          "id": "u2",
          "source": {
            "label": "src-d",
            "ref": "c3JjLWQ"
          },
          "result": "available",
          "checkedAt": "2026-12-12T09:30:00Z",
          "error": "",
          "stale": false,
          "gitRef": "v2",
          "currentPins": [
            {
              "path": "src-d",
              "sha": "3333333333333333333333333333333333333333"
            }
          ],
          "proposedPins": [
            {
              "path": "src-d",
              "sha": "4444444444444444444444444444444444444444"
            }
          ],
          "pinOnly": false,
          "postponed": true,
          "returning": true,
          "components": [],
          "blockers": [],
          "ready": true
        }
      ]
    }
  },
  {
    "kind": "updates",
    "revision": 8,
    "error": {
      "code": "canceled",
      "message": "context canceled"
    },
    "updates": {
      "updates": []
    }
  }
];
