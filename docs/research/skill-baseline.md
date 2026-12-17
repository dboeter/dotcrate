# Skill baseline: what it costs to show a runtime every skill

This is the baseline for the [skill router](../plans/skill-router-design.md),
measured on 2026-12-17. One real library was installed in
full for Claude Code. We measured the context its skill listing takes, and
whether the model loads the right skill. The
[comparison](skill-router-comparison.md) sets a small preset plus a router
against these numbers.

- **The listing costs 2,352 tokens**, 1.4 times the usual estimate. The
  router plan assumed about 5,100 tokens, for 81 skills. The migrated
  library has 42, and the runtime lists only 23 of them: the other 19 have
  `disable-model-invocation` set.
- **A task that needs one skill got it in 71 of 76 sessions (93 %).** Four
  of the five failures are one task. No session loaded a wrong skill.
- **A task that needs two skills got both in 14 of 20 sessions (70 %).** The
  first skill was right in all 20. The six others do not show a wrong choice:
  the trial project gave the model nothing to do in the second step. Three of
  the five tasks are free of this problem, and they succeeded in 12 of 12.

These two-skill numbers replace an earlier run, whose stop rule was wrong
([below](#the-corrected-stop-rule)).

## Method

| Item | Value |
| --- | --- |
| Runtime | Claude Code 2.1.349 on Linux (WSL2), automatic update off |
| Model | `claude-opus-5-5`, effort `medium`, context window 1M tokens |
| Library | the migrated configuration, installed by DotCrate into a temporary home |
| Corpus | 42 skills installed, 23 listed to the model, 19 hidden from it |
| Tasks | 29: 6 frequent, 7 rare, 6 ambiguous, 5 multi-domain, 5 that need no skill |
| Repeats | 4 per task, so 116 scored sessions, in an order shuffled per round |

The tasks, the acceptable skills for each with a reason, the scoring and the
decision criteria were committed before the first run of the task set. They
did not change afterwards; only the stop rule did. They are in a private repository, because they
reveal a personal library. "Frequent" and "rare" are our judgment, not a
usage count.

**Isolation.** Each session ran in a small invented Python project whose
`.claude/skills` held the library. Only project settings were read. Hooks,
user plugins, MCP servers, memory, bundled skills and shell execution in
skills were off. The recorded listing showed all 23 descriptions in full.
What remained beside the library: the runtime's system prompt, the
definitions of four tools, environment, date and account lines, and one
skill of the runtime itself. The control setup, with an empty skills
directory, has all of these too.

**Nothing is carried out.** The model had only `Skill`, `Read`, `Glob` and
`Grep`. The session ends by this rule:

- *Every need is met, or the task has none*: stop after the first response
  that follows a load and loads nothing more, or when the model has written
  600 characters of an answer.
- *A need is still open*: do not stop. The model ends its turn itself, or the
  limit of 12 responses ends the session.
- *The model ends its turn with one need met and one open*: send once "Fine.
  Go on with the rest of my request." A first step often ends in a question
  to the user. The message names no skill. A task with one need cannot get it.

**Scoring.**

- *Success*: every need of the task is met by an acceptable skill. For a
  task without a need: nothing is loaded except a broad skill.
- *Wrong load*: a skill that is not acceptable for the task, not named
  beforehand as a fitting companion, and not broad.
- *Broad load*: one of two skills whose descriptions claim almost every
  session. These are counted apart.

The 95 % intervals resample whole tasks, because four repeats of one task
are not independent.

## Estimated cost

Characters of name and description, divided by 4:

| Skills | Characters | Estimated tokens |
| --- | --- | --- |
| 23 listed | 6,839 | 1,710 |
| all 42 installed | 9,409 | 2,352 |

The estimate for all 42 equals the measured number below by coincidence.
The 19 hidden skills are not in the context.

## Measured cost

Tokens of the first request as the runtime reports them (input, cache write
and cache read together), for the same one-line prompt:

| Setup | Runs | Tokens |
| --- | --- | --- |
| empty library | 4 | 5,566 in every run |
| full library | 4 | 7,918 in every run |
| **difference** | | **2,352** |

That is 2.9 characters per token, not 4: estimates divided by 4 are about
27 % too low here. The listing is 30 % of this stripped context. A normal
session has more tools and instructions, so there its share is smaller.

When the context was already cached, the listing added $0.0005 to the
reported cost of a request. Writing it to the cache once costs about $0.019.
That last number is derived from the reported costs, not observed alone.

## Selection

| Class | Tasks | Success | 95 % interval | Per round (%) | Missed needs | Wrong loads | Sessions with a broad load |
| --- | --- | --- | --- | --- | --- | --- | --- |
| frequent | 6 | 24/24 (100 %) | see below | 100, 100, 100, 100 | 0 | 0 | 0 |
| rare | 7 | 27/28 (96 %) | 89–100 % | 100, 100, 100, 86 | 1 | 0 | 4 |
| ambiguous | 6 | 20/24 (83 %) | 50–100 % | 83, 83, 83, 83 | 4 | 0 | 7 |
| **one skill needed** | 19 | **71/76 (93 %)** | 82–100 % | 95, 95, 95, 89 | 5 | 0 | 11 |
| multi-domain | 5 | 14/20 (70 %) | 30–100 % | 60, 80, 60, 80 | 6 | 0 | 1 |
| no skill needed | 5 | 20/20 (100 %) | see below | 100, 100, 100, 100 | – | 0 | 3 |

Where every session succeeded, resampling gives no useful interval. Read
100 % as "no failure seen in this many tasks". No session loaded two
skills for one need. The row "one skill needed" was added after the runs.
All tasks that need a skill together, as planned: 85/96 (89 %), interval
75–99 %.

**The failures with one skill.** One ambiguous task failed in all 4 sessions. One rare task
failed in 1 of 4. Each time the model loaded a broad skill and then answered
without the specific one. The other 17 single-skill tasks succeeded in all
sessions. Where six skills share the same trigger sentence, the model chose
the same one each time.

**The multi-domain tasks.** We call the five tasks M1 to M5:

| Task | Both skills loaded | Before the follow-up message | Why not |
| --- | --- | --- | --- |
| M1 | 4/4 | 4/4, both in the first response | – |
| M2 | 4/4 | 0/4 | – |
| M3 | 2/4 | 0/4 | the project held no changes to work on |
| M4 | 4/4 | 0/4 | – |
| M5 | 0/4 | 0/4 | step 2 needs the result of step 1, which a read-only session cannot produce |

In 16 sessions the model ended its turn after step 1. It asked the user a
question, or said that a tool or the changes were missing. In 10 of them it
loaded the second skill after the follow-up message. In the other 6 it
refused step 2 because there was nothing to work on. That is sensible
behaviour, so these 6 say nothing about selection. The planned scoring still
counts them as missed.

**Tasks without a need.** Three of 20 sessions loaded a broad skill, all on
the same task. The other 17 loaded nothing.

## The corrected stop rule

The first rule ended every session after the first response that followed a
load and loaded nothing more. A model does a two-step request one step at a
time. In 16 of the 20 multi-domain sessions the harness stopped it during
step 1, so the second skill could be neither loaded nor missed. Those
sessions scored 4 of 20. This was a fault of the instrument: the recordings
show the interrupt arriving while step 1 was under way. We wrote and
committed the correction before the rerun, and left the tasks, expected
skills, scoring and criteria as they were. The 20 old results are kept apart
and are in no table here.

**Did the old rule affect other tasks?** We replayed the new rule over the 96
recorded sessions of the tasks with one or no need. In 91 it stops at the
same point. The other 5 are the failures with one skill, where the old rule
could stop while the need was open. Three of them had already ended by
themselves, so they are real failures. Two, both of the ambiguous task that
failed 4 times, were cut while the model wrote its answer. A later load
there is unlikely but not excluded. If both had succeeded, the ambiguous
class would be 22/24 and the single-skill total 73/76. No success can have
become a failure by this, and no task without a need is affected.

Both rules stop soon after every need is met. A wrong load later in a session
would not be seen, so "no wrong loads" holds up to the choice only.

## Session totals up to the choice

| Class | Context at stop, median (range) | Input summed over requests, median | Reported cost, median | Seconds to the last needed load, median (range) |
| --- | --- | --- | --- | --- |
| frequent | 9,734 (8,355–15,966) | 17,666 | $0.036 | 1.2 (0.8–3.0) |
| rare | 10,810 (8,712–14,796) | 19,576 | $0.043 | 1.2 (0.9–2.7) |
| ambiguous | 11,730 (9,010–17,309) | 20,261 | $0.059 | 1.4 (0.9–4.8) |
| multi-domain | 14,598 (12,236–21,650) | 73,071 | $0.105 | 8.3 (1.0–59.8) |
| no skill needed | 8,110 (7,920–9,071) | 16,033 | $0.015 | – |

The context at stop also holds files the model read. The multi-domain row
includes the work on step 1 and the follow-up message, so do not compare it
with the other rows. Costs depend on what the cache still held. Seconds count
from the start of the process and include network time.

**Budget used:** 150 sessions, the limit, and $7.73 as reported by the
runtime: 6 pilot, 6 context, 116 task sessions, 20 repeated multi-domain
sessions ($2.32), and 2 attempts that a usage limit refused before the model
answered ($0). The refused attempts were run again after the reset and are
not in the tables.

## Limitations

- One library, one runtime, one model and one effort level.
- The task author knew the skill descriptions, and several tasks use their
  trigger words. Real requests are vaguer, so real success may be lower.
- The personal instruction file, hooks and plugins were absent. They can
  change which skill is loaded.
- The model could not write or run commands, and sometimes said so. This may
  change what it loads after the first skill, and it made the second step of
  one task impossible.
- The follow-up message is an extra user turn. Without it, only one of the
  five multi-domain tasks loaded both skills.
- Each session is one short request. Selection late in a long session was
  not measured.
- The 19 hidden skills were not tested: the model cannot choose them.

## What this means for the router and the comparison

1. **There is little to save.** A router can save at most 2,352 tokens,
   minus its own description and the resident skills. One load added about
   3,000 tokens (median, with files read), so one extra catalog read can
   undo the saving.
2. **There is little quality to gain on single-skill tasks.** The failures
   came from a broad description, not from the number of skills. Compare a
   narrower description of that skill as a cheap alternative. (Tested later: it did
   not repair the ambiguous task, see the
   [comparison](skill-router-comparison.md#a-cheap-alternative-exploratory).)
3. **Use the stop rule unchanged.** It knows the needs of the task, not the
   setup. Reading `.../<name>/SKILL.md` counts as loading that skill, so a
   router's loads count. If catalogs point outside the project, the session
   must be allowed to read there.
4. **Repair two multi-domain tasks for both setups.** Give the project a
   branch with changes for M3. Replace M5, or put the result of its first
   step in the project. Then run these two again for the baseline (8
   sessions) and for the router. Until then they can hide a difference:
   compare the multi-domain class on M1, M2 and M4.
5. **Decide what catalogs do with hidden skills.** A catalog that lists them
   lets the model reach skills that their author reserved for the user. It
   also makes the two setups differ in more than routing.
6. **Use the same versions.** Repeat a part of the baseline if the runtime,
   the model or the library has changed.

The decision criteria, fixed before the runs. The router arm uses the same
tasks, scoring, model, effort and repeats:

| # | Keep the router if |
| --- | --- |
| 1 | success on tasks that need a skill is at most 5 points lower, on no class more than 10 points lower, and no task falls from 3–4 to 0–1 of 4 |
| 2 | the initial context is at least 1,000 measured tokens smaller |
| 3 | the median context at stop on frequent tasks is not higher, and the total reported cost is at most 10 % higher |
| 4 | tasks without a need cause no more loads |
| 5 | the median time to the last needed load is at most 3 s longer |

If 1 fails, do not expand routing. If 1 holds but 2 or 3 fails, routing does
not pay at this library size. If success is at least 10 points higher, and
the interval of the paired difference is above 0, keep the router even if 3
fails. A difference smaller than the spread between rounds is no difference.

## How to repeat it

The scripts are in [`skill-baseline/`](skill-baseline/). They need Python 3
with PyYAML, and a logged-in `claude`. Copy them to a private directory
first: they write results beside themselves, and the results name skills.

1. Install the library into a temporary home, so that nothing real changes:
   `env -i HOME=<tmp> PATH=/usr/bin:/bin DOTCRATE_CONFIG=<config> dotcrate install`.
   Run `test_run_one.py` once: it tests the stop rule against a fake `claude`.
2. Run `corpus.py <tmp>/.claude/skills` for sizes and hidden skills.
3. Run `mkproj.sh <small project> <tmp>/.claude/skills <dir>` for the full
   setup, and again with `""` as skills directory for the control. The small
   project needs `README.md`, `src/`, `tests/` and `docs/`.
4. Run `run_one.py` on both with the prompt "Reply with the single word OK."
   The difference in tokens of the first response is the cost of the listing.
   Use `--keep-session` once and read the `skill_listing` entry of the
   transcript to see what the model was shown.
5. Write `tasks.json` (the format is in `trial.py`) and commit it. Then run
   `trial.py run tasks.json <project> results --repeats 4`, and
   `trial.py score tasks.json results`. It continues where it stopped, stops
   at a usage limit, and keeps a ledger with a limit on sessions and cost.

The runtime uses your normal login. The scripts do not read it. With
`--keep-session` the runtime writes a transcript to your own configuration
directory. The runtime may also update its own state files there.
