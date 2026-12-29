// Written by the golden test of internal/ui (go test ./internal/ui -update).
// Do not edit. tsc checks this literal against the hand-written type.
import type { StateResponse } from "../types";

export const state: StateResponse = {
  "revision": 7,
  "state": {
    "configDir": "/home/u/.config/dotcrate",
    "home": "/home/u",
    "components": [
      {
        "id": "skills/own/hello",
        "type": "skills",
        "origin": "own",
        "name": "hello",
        "description": "Says hello. Use when someone arrives.",
        "key": {
          "label": "own/hello",
          "ref": "b3duL2hlbGxv"
        },
        "installed": {
          "label": "hi",
          "ref": "aGk"
        },
        "preview": {
          "label": "/home/u/.config/dotcrate/skills/hello/SKILL.md",
          "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL3NraWxscy9oZWxsby9TS0lMTC5tZA"
        },
        "runtimes": {
          "antigravity": "not-selected",
          "claude": "included",
          "codex": "excluded",
          "other": "unsupported"
        },
        "vendored": false,
        "source": "",
        "pins": [],
        "approval": "own",
        "refused": "",
        "digest": "",
        "selected": true,
        "update": "",
        "tags": [
          "writing"
        ],
        "tagId": {
          "label": "skills/own/hello",
          "ref": "c2tpbGxzL293bi9oZWxsbw"
        }
      },
      {
        "id": "skills/src-a/x",
        "type": "skills",
        "origin": "src-a",
        "name": "x",
        "description": "",
        "key": {
          "label": "src-a/x",
          "ref": "c3JjLWEveA"
        },
        "installed": {
          "label": "x",
          "ref": "eA"
        },
        "preview": {
          "label": "/home/u/.config/dotcrate/upstream/src-a/skills/x/SKILL.md",
          "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL3Vwc3RyZWFtL3NyYy1hL3NraWxscy94L1NLSUxMLm1k"
        },
        "runtimes": {
          "claude": "included"
        },
        "vendored": true,
        "source": "src-a",
        "pins": [
          "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
        ],
        "approval": "approved",
        "refused": "",
        "digest": "sha256-v1:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
        "selected": true,
        "update": "available",
        "tags": [],
        "tagId": {
          "label": "skills/src-a/x",
          "ref": "c2tpbGxzL3NyYy1hL3g"
        }
      },
      {
        "id": "skills/src-a/y",
        "type": "skills",
        "origin": "src-a",
        "name": "y",
        "description": "",
        "key": {
          "label": "src-a/y",
          "ref": "c3JjLWEveQ"
        },
        "installed": {
          "label": "y",
          "ref": "eQ"
        },
        "preview": {
          "label": "/home/u/.config/dotcrate/upstream/src-a/skills/y/SKILL.md",
          "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL3Vwc3RyZWFtL3NyYy1hL3NraWxscy95L1NLSUxMLm1k"
        },
        "runtimes": {
          "claude": "included"
        },
        "vendored": true,
        "source": "src-a",
        "pins": [],
        "approval": "needs-review",
        "refused": "",
        "digest": "sha256-v1:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
        "selected": true,
        "update": "reviewed",
        "tags": [],
        "tagId": {
          "label": "skills/src-a/y",
          "ref": "c2tpbGxzL3NyYy1hL3k"
        }
      },
      {
        "id": "agents/src-b/z",
        "type": "agents",
        "origin": "src-b",
        "name": "z",
        "description": "",
        "key": {
          "label": "src-b/z",
          "ref": "c3JjLWIveg"
        },
        "installed": {
          "label": "z",
          "ref": "eg"
        },
        "preview": {
          "label": "/home/u/.config/dotcrate/upstream/src-b/agents/z.md",
          "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL3Vwc3RyZWFtL3NyYy1iL2FnZW50cy96Lm1k"
        },
        "runtimes": {
          "claude": "not-selected"
        },
        "vendored": true,
        "source": "src-b",
        "pins": [],
        "approval": "refused",
        "refused": "z.md is not a regular file\\na vendored component must be plain files",
        "digest": "",
        "selected": false,
        "update": "",
        "tags": [],
        "tagId": {
          "label": "agents/src-b/z",
          "ref": "YWdlbnRzL3NyYy1iL3o"
        }
      }
    ],
    "runtimes": [
      {
        "name": "claude",
        "installed": true,
        "types": [
          "skills",
          "agents",
          "hooks"
        ],
        "lists": {
          "agents": {
            "mode": "list",
            "names": [
              {
                "label": "reviewer",
                "ref": "cmV2aWV3ZXI"
              },
              {
                "label": "scout",
                "ref": "c2NvdXQ"
              }
            ],
            "exclude": [],
            "preset": ""
          },
          "hooks": {
            "mode": "none",
            "names": [],
            "exclude": [],
            "preset": ""
          },
          "skills": {
            "mode": "all",
            "names": [],
            "exclude": [
              {
                "label": "draft",
                "ref": "ZHJhZnQ"
              }
            ],
            "preset": ""
          }
        }
      },
      {
        "name": "codex",
        "installed": false,
        "types": [
          "skills"
        ],
        "lists": {
          "skills": {
            "mode": "list",
            "names": [
              {
                "label": "hi",
                "ref": "aGk"
              }
            ],
            "exclude": [],
            "preset": "lean"
          }
        }
      }
    ],
    "records": [
      {
        "line": "render|claude|/home/u/.config/dotcrate/skills/hello|/home/u/.claude/skills/hi|managed",
        "kind": "render",
        "owner": "claude",
        "source": {
          "label": "/home/u/.config/dotcrate/skills/hello",
          "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL3NraWxscy9oZWxsbw"
        },
        "destination": {
          "label": "/home/u/.claude/skills/hi",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NraWxscy9oaQ"
        },
        "componentId": "skills/own/hello",
        "origin": "own",
        "component": "hello",
        "installed": "hi",
        "renderer": "skill"
      },
      {
        "line": "seed|shared|/home/u/.config/dotcrate/notes.md|/home/u/notes.md|",
        "kind": "seed",
        "owner": "shared",
        "source": {
          "label": "/home/u/.config/dotcrate/notes.md",
          "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL25vdGVzLm1k"
        },
        "destination": {
          "label": "/home/u/notes.md",
          "ref": "L2hvbWUvdS9ub3Rlcy5tZA"
        },
        "componentId": "",
        "origin": "",
        "component": "",
        "installed": "",
        "renderer": ""
      },
      {
        "line": "merge|claude|/home/u/.config/dotcrate/settings.json|/home/u/.claude/settings.json|json",
        "kind": "merge",
        "owner": "claude",
        "source": {
          "label": "/home/u/.config/dotcrate/settings.json",
          "ref": "L2hvbWUvdS8uY29uZmlnL2RvdGNyYXRlL3NldHRpbmdzLmpzb24"
        },
        "destination": {
          "label": "/home/u/.claude/settings.json",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NldHRpbmdzLmpzb24"
        },
        "componentId": "",
        "origin": "",
        "component": "",
        "installed": "",
        "renderer": ""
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
    "planError": "runtime codex has no destination for agents\\nremove the agents list",
    "status": [
      {
        "code": "OK",
        "owner": "claude",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/skills/hi/SKILL.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NraWxscy9oaS9TS0lMTC5tZA"
        },
        "key": "",
        "reason": "",
        "action": "",
        "componentId": "skills/own/hello",
        "type": "skills",
        "origin": "own",
        "component": "hello",
        "installed": "hi",
        "edited": false,
        "adoptable": false
      },
      {
        "code": "MISSING",
        "owner": "claude",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/skills/hi/notes.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NraWxscy9oaS9ub3Rlcy5tZA"
        },
        "key": "",
        "reason": "",
        "action": "",
        "componentId": "skills/own/hello",
        "type": "skills",
        "origin": "own",
        "component": "hello",
        "installed": "hi",
        "edited": false,
        "adoptable": false
      },
      {
        "code": "DRIFTED",
        "owner": "claude",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/agents/scout.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL2FnZW50cy9zY291dC5tZA"
        },
        "key": "",
        "reason": "",
        "action": "",
        "componentId": "agents/own/scout",
        "type": "agents",
        "origin": "own",
        "component": "scout",
        "installed": "scout",
        "edited": true,
        "adoptable": true
      },
      {
        "code": "STALE",
        "owner": "",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/skills/old/SKILL.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NraWxscy9vbGQvU0tJTEwubWQ"
        },
        "key": "",
        "reason": "",
        "action": "release",
        "componentId": "",
        "type": "skills",
        "origin": "",
        "component": "",
        "installed": "old",
        "edited": false,
        "adoptable": false
      },
      {
        "code": "STALE",
        "owner": "",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/skills/unedited/SKILL.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NraWxscy91bmVkaXRlZC9TS0lMTC5tZA"
        },
        "key": "",
        "reason": "",
        "action": "delete",
        "componentId": "",
        "type": "skills",
        "origin": "",
        "component": "",
        "installed": "unedited",
        "edited": false,
        "adoptable": false
      },
      {
        "code": "STALE",
        "owner": "",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/skills/gone/SKILL.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NraWxscy9nb25lL1NLSUxMLm1k"
        },
        "key": "",
        "reason": "",
        "action": "none",
        "componentId": "",
        "type": "skills",
        "origin": "",
        "component": "",
        "installed": "gone",
        "edited": false,
        "adoptable": false
      },
      {
        "code": "STALE",
        "owner": "",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/skills/renamed/SKILL.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NraWxscy9yZW5hbWVkL1NLSUxMLm1k"
        },
        "key": "",
        "reason": "",
        "action": "retire",
        "componentId": "",
        "type": "skills",
        "origin": "",
        "component": "",
        "installed": "renamed",
        "edited": false,
        "adoptable": false
      },
      {
        "code": "STALE",
        "owner": "",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/hooks/linked/HOOK.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL2hvb2tzL2xpbmtlZC9IT09LLm1k"
        },
        "key": "",
        "reason": "",
        "action": "release-other",
        "componentId": "",
        "type": "hooks",
        "origin": "",
        "component": "",
        "installed": "linked",
        "edited": false,
        "adoptable": false
      },
      {
        "code": "STALE",
        "owner": "",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/skills/locked/SKILL.md",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NraWxscy9sb2NrZWQvU0tJTEwubWQ"
        },
        "key": "",
        "reason": "",
        "action": "refuse",
        "componentId": "",
        "type": "skills",
        "origin": "",
        "component": "",
        "installed": "locked",
        "edited": false,
        "adoptable": false
      },
      {
        "code": "INVALID",
        "owner": "claude",
        "runtime": "claude",
        "destination": {
          "label": "/home/u/.claude/settings.json",
          "ref": "L2hvbWUvdS8uY2xhdWRlL3NldHRpbmdzLmpzb24"
        },
        "key": "/hooks",
        "reason": "not an object\\nfix the file",
        "action": "",
        "componentId": "",
        "type": "",
        "origin": "",
        "component": "",
        "installed": "",
        "edited": false,
        "adoptable": false
      }
    ],
    "overrides": [
      {
        "key": {
          "label": "own/hello",
          "ref": "b3duL2hlbGxv"
        },
        "installed": "hi"
      }
    ],
    "presets": [
      {
        "name": "lean",
        "list": {
          "mode": "list",
          "names": [
            {
              "label": "hi",
              "ref": "aGk"
            }
          ],
          "exclude": [],
          "preset": ""
        },
        "runtimes": [
          "codex"
        ],
        "selects": [
          {
            "label": "hi",
            "ref": "aGk"
          }
        ],
        "problem": ""
      },
      {
        "name": "old",
        "list": {
          "mode": "all",
          "names": [],
          "exclude": [
            {
              "label": "ghost",
              "ref": "Z2hvc3Q"
            }
          ],
          "preset": ""
        },
        "runtimes": [],
        "selects": [],
        "problem": "skills: exclude names unknown skill \"ghost\"\ncheck the name"
      }
    ],
    "sources": [
      {
        "name": {
          "label": "src-a",
          "ref": "c3JjLWE"
        },
        "contentPath": "src-a/skills",
        "url": "https://example.com/a.git",
        "gitRef": "main",
        "stagedGitRef": "v2",
        "pin": "0123456789abcdef0123456789abcdef01234567",
        "newRootPath": "skills",
        "includePaths": [
          "skills/x/**/*"
        ]
      },
      {
        "name": {
          "label": "src-b",
          "ref": "c3JjLWI"
        },
        "contentPath": "src-b",
        "url": "https://example.com/b.git",
        "gitRef": "main",
        "stagedGitRef": "",
        "pin": "",
        "newRootPath": "",
        "includePaths": []
      }
    ],
    "dirty": [
      "install.yml",
      "sources.yml"
    ],
    "needs": [
      {
        "kind": "unsaved",
        "count": 2,
        "text": "Staged edits in install.yml, sources.yml are not saved"
      },
      {
        "kind": "plan",
        "count": 1,
        "text": "The staged config does not compose"
      },
      {
        "kind": "check",
        "count": 1,
        "text": "1 check error blocks install"
      },
      {
        "kind": "review",
        "count": 1,
        "text": "1 vendored component awaits approval"
      },
      {
        "kind": "drift",
        "count": 9,
        "text": "9 installed files differ from the plan: 1 missing, 1 drifted, 1 invalid, 6 stale"
      },
      {
        "kind": "unpinned",
        "count": 1,
        "text": "1 source is not pinned"
      }
    ],
    "planDigest": "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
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
    ],
    "postponed": [
      {
        "id": "h2.proposed",
        "source": {
          "label": "src-d",
          "ref": "c3JjLWQ"
        },
        "at": "2026-12-12T09:30:00Z",
        "gitRef": "v2",
        "pins": [
          {
            "path": "src-d",
            "sha": "4444444444444444444444444444444444444444"
          }
        ],
        "note": "waits for\nthe go upgrade"
      }
    ],
    "tags": {
      "stale": [
        {
          "id": {
            "label": "skills/own/gone",
            "ref": "c2tpbGxzL293bi9nb25l"
          },
          "tags": [
            "old"
          ]
        }
      ],
      "problem": "tags.yml: line 2: did not find expected key"
    }
  }
};
