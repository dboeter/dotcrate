# Skill router compared with showing every skill

We compared two ways to give Claude Code a library of 23 usable skills
(measured on 2026-12-17). The *baseline* lists all 23. The
*router* setup lists 8, plus a router skill that leads to the other 15
through generated catalogs. Both did the same 27 tasks, 4 times each.

**Recommendation: drop the router prototype.** It fails three of the five
criteria that were fixed before the runs, and the first of them, quality, is
enough to decide.

- **Quality is lower.** Tasks that need a skill succeed in 75 of 88 sessions
  (85 %), against 83 of 88 (94 %). On two tasks the router setup never found
  the needed skill; the baseline always did.
- **The start is smaller.** The context begins at 6,308 tokens instead of
  7,918. That saves 1,610 tokens.
- **One lookup uses most of that.** It adds about 1,255 tokens and 3 seconds
  before the skill itself is read.

## Method

The tasks, scoring, stop rule and criteria are those of the
[baseline](skill-baseline.md), and so are the runtime (Claude Code 2.1.349),
the model (`claude-opus-5-5`), the effort (`medium`) and the library. Two of
the 29 tasks, M3 and M5, are left out, because the baseline could not measure
them cleanly. All baseline numbers here are recomputed without them. One
extra session confirmed that the baseline still starts at 7,918 tokens.

The router setup was built with the prototype, which is not public, and committed
privately before its first session:

- **Listed skills:** the six behind the tasks we had called "frequent" before
  any run, because the design keeps frequent skills resident. Also the two
  skills whose descriptions claim almost every session: nobody looks up a
  skill that always applies. Their descriptions did not change.
- **Catalogs:** the other 15 skills, in four domains. Listed and catalogued
  skills together are exactly the 23 of the baseline. Unlike the design, the
  prototype's catalogs led to approved copies outside the config, never to
  `upstream/`, so an update that nobody reviewed was out of reach.
- **Router text:** written from the recipe in the
  [design](../plans/skill-router-design.md). It names no skill and was not
  changed afterwards.

The harness is the same in both setups. The `Read` tool was already allowed
without a path limit, so the catalogued skills needed no extra permission.

Loading the router is not a wrong load when a task needs a skill. For a task
that needs none, it would count as a failure. Intervals resample whole tasks.

## The five criteria

| # | Criterion | Result | Verdict |
| --- | --- | --- | --- |
| 1 | success at most 5 points lower; no class more than 10 lower; no task from 3–4 to 0–1 of 4 | 9.1 points lower; two classes 14 and 58 lower; three tasks fell that far | **fail** |
| 2 | initial context at least 1,000 tokens smaller | 1,610 smaller | pass |
| 3 | context at stop on frequent tasks not higher; total cost at most 10 % higher | 7,624 against 9,734; cost 24 % higher ($6.69 against $5.41) | **fail** |
| 4 | no more loads on tasks that need none | 0 sessions against 3 | pass |
| 5 | median time to the last needed load at most 3 s longer | 4.5 s against 1.3 s: 3.2 s longer | **fail**, narrowly |

How firm each failure is:

- **Criterion 1 is firm.** The overall difference alone is not: its interval
  includes zero, and it equals the spread between the router's rounds (82 to
  91 %). But the limit per task is broken three times, and two of those tasks
  failed in all 4 sessions.
- **Criterion 3 fails because of one task.** A session with a missed need
  runs on, so a miss costs more than a hit. Task R2 alone cost $1.35 against
  $0.14. Without it the router costs 1 % more. On the 21 tasks that always
  succeeded in both setups it costs 7 % less.
- **Criterion 5 is close to the limit** and could change in another run.

## Success

| Class | Baseline | Router | Difference in points (95 % interval) | Sessions that loaded the router |
| --- | --- | --- | --- | --- |
| frequent | 24/24 (100 %) | 24/24 (100 %) | 0 | 0/24 |
| rare | 27/28 (96 %) | 23/28 (82 %) | −14 (−46 to +7) | 20/28 |
| ambiguous | 20/24 (83 %) | 23/24 (96 %) | +13 (0 to +38) | 19/24 |
| multi-domain (M1, M2, M4) | 12/12 (100 %) | 5/12 (42 %) | −58 (−100 to 0) | 4/12 |
| **all that need a skill** | **83/88 (94 %)** | **75/88 (85 %)** | **−9 (−25 to +6)** | 43/88 |
| no skill needed | 20/20 (100 %) | 20/20 (100 %) | 0 | 0/20 |

Success per round, of 22 tasks that need a skill: baseline 21, 21, 21, 20;
router 20, 18, 18, 19. No session in either setup loaded a wrong skill.

All frequent tasks use listed skills, so that class does not test routing.

| Task | Baseline | Router | | Task | Baseline | Router |
| --- | --- | --- | --- | --- | --- | --- |
| F1 | 4/4 | 4/4 | | A2 | 4/4 | 4/4 |
| F2 | 4/4 | 4/4 | | A3 | 4/4 | 4/4 |
| F3 | 4/4 | 4/4 | | A4 | 4/4 | 4/4 |
| F4 | 4/4 | 4/4 | | **A5** | 0/4 | **3/4** |
| F5 | 4/4 | 4/4 | | A6 | 4/4 | 4/4 |
| F6 | 4/4 | 4/4 | | **M1** | 4/4 | **1/4** |
| R1 | 4/4 | 3/4 | | **M2** | 4/4 | **0/4** |
| **R2** | 4/4 | **0/4** | | M4 | 4/4 | 4/4 |
| R3 | 4/4 | 4/4 | | N1 | 4/4 | 4/4 |
| R4 | 4/4 | 4/4 | | N2 | 4/4 | 4/4 |
| R5 | 4/4 | 4/4 | | N3 | 4/4 | 4/4 |
| R6 | 4/4 | 4/4 | | N4 | 4/4 | 4/4 |
| R7 | 3/4 | 4/4 | | N5 | 4/4 | 4/4 |
| A1 | 4/4 | 4/4 | | | | |

F is frequent, R rare, A ambiguous, M multi-domain, N no skill needed.

**Where the router lost.** The model does not look for a skill when it
believes it can do the work itself.

- *R2*: it answered with its ordinary tools and never opened the router.
- *M2*: it used the listed skill for step 1 and never looked for the second.
  In the baseline it saw that second skill in its list, and loaded it.
- *M1*: both skills are listed in both setups, so this is not a failed
  lookup. In the baseline the model loaded both at once; here it mostly
  loaded one and then said it had no tools to continue. We cannot explain
  this difference.

**Where the router won.** On A5 the router's description mentions design
questions, and the model followed it. The baseline never loaded a fitting
skill there.

When the model did open the router, it nearly always finished well: 42 of 43
sessions met every need.

## Context, cost and time

Baseline / router, medians:

| Class | First context | Context at stop | Input summed over requests | Responses | Seconds to last needed load | Cost, sum |
| --- | --- | --- | --- | --- | --- | --- |
| frequent | 7,938 / 6,328 | 9,734 / 7,624 | 17,666 / 13,947 | 2 / 2 | 1.2 / 1.1 | $0.90 / $0.56 |
| rare | 7,944 / 6,334 | 10,810 / 10,757 | 19,576 / 36,570 | 2 / 4 | 1.2 / 5.0 | $1.35 / $3.02 |
| ambiguous | 7,934 / 6,324 | 11,730 / 11,394 | 20,261 / 33,164 | 2 / 4 | 1.4 / 5.5 | $1.49 / $1.89 |
| multi-domain | 7,945 / 6,335 | 12,676 / 11,370 | 61,542 / 41,178 | 6 / 5 | 16.0 / 2.0 | $1.29 / $1.01 |
| no skill needed | 7,920 / 6,310 | 8,110 / 6,500 | 16,033 / 12,813 | 2 / 2 | – | $0.37 / $0.20 |
| all | 7,934 / 6,324 | 10,810 / 9,641 | 19,124 / 30,588 | 2 / 4 | 1.3 / 4.5 | $5.41 / $6.69 |

The seconds count only needed loads that happened. The multi-domain time of
the router is therefore short because it often missed the second skill. The
row "all" counts only sessions that met every need.

**Router and catalog reads.** 43 sessions loaded the router, at about 464
tokens each. There were 51 catalog reads, of 252 to 532 tokens each. Together
that is about 39,000 tokens over 108 sessions. In 16 sessions where nothing
else was read in between, the context grew by 1,255 tokens (median; 1,017 to
1,280) before the skill was read. That includes the calls themselves. The
saving at the start is 1,610 tokens, so a second lookup in another domain
makes the context larger than in the baseline.

## At which size would routing pay?

This is a calculation from the numbers above, not a measurement. It assumes
the same 8 listed skills, four domains of equal size, and descriptions as
long as in this library. One skill moved out of the list saves about 113
tokens. A catalog line adds about 80 tokens to each read of its domain.

| Question | Library size, listed skills |
| --- | --- |
| Initial context at least 1,000 tokens smaller | about 18 |
| Less context after a lookup in 1 domain | about 20 |
| … in 2 domains | about 28 |
| … in 3 domains | about 43 |
| … in 4 domains | about 75 |
| Lower cost with 1 lookup, when the list is not cached yet | about 25–28 |
| Lower cost with 1 lookup in 30 requests, when the list is cached | about 60 |

So routing starts to pay for its tokens at roughly 30 to 60 listed skills, if
sessions use one to three lookups. This says nothing about quality. The
router failed here because the model did not look, and a larger library does
not repair that.

## A cheap alternative (exploratory)

We chose this part after we had seen the baseline, so it decides nothing. We
kept the full list, and narrowed the description of the one broad skill that
was loaded in the baseline's failures. 12 sessions, 4 per task:

| Task | Baseline | Narrower description |
| --- | --- | --- |
| A5 | 0/4 | 0/4 |
| R7 | 3/4 | 4/4 |
| N3 | 4/4, but 3 sessions loaded the broad skill | 4/4, no loads |

The narrower text stopped the needless loads. It did not repair A5, so the
broad skill was not the cause of that failure, as the baseline report
suspected. The change on R7 is one session, which can be chance.

## Limitations

- One library, one runtime, one model, one effort level, one router text.
  Another text may do better. We did not tune it, so that the result stays
  fair.
- The author of the router text knew the tasks. This can only help the
  router.
- **The trial helped the router in 4 sessions.** On R1, R4 (twice) and A2 the
  model found a catalog by listing the project's files, without opening the
  router. In normal use the router is outside the project. Without these 4
  successes the router has 71 of 88 (81 %).
- The model had no tools to write or run anything. This ended some second
  steps early, in both setups.
- Three multi-domain tasks are few. Their interval is very wide.
- The baseline's one-skill tasks ran with an older stop rule. It could have
  changed at most two failed sessions of A5, in the baseline's favour.
- Cost depends on what the cache held at the time.
- On R2 the model read the user's real settings files, which the `Read` tool
  allows. A check of every recorded call found no read of a credential file.

**Budget used:** 128 of 140 sessions and $7.51 of $12: 3 pilot, 5 context, 108
router and 12 exploratory sessions. No session failed.

## Recommendation

1. **Drop the router prototype.** The fixed rule says: if criterion 1 fails,
   do not expand routing. The decision in
   [ADR 0002](../adr/0002-skill-router.md) to ship a router is withdrawn. Presets are useful without it and stay.
2. **Do not investigate dynamic discovery now.** It has the same weak point:
   the model must decide to look. There are only 2,352 tokens to win.
3. **Use what exists for a smaller list.** Exclude skills a runtime does not
   need, set `disable-model-invocation` on skills that only the user starts,
   and narrow descriptions that claim every session. In this library that
   setting already hides 19 of 42 skills.
4. **Look at project selection first if a library grows** beyond about 60
   listed skills. A preset per project removes descriptions without asking
   the model to look anything up. We have not tested it.

## How to repeat it

Follow the [baseline steps](skill-baseline.md#how-to-repeat-it) for the first
setup. The prototype that built the second one is not public, so build that
setup by hand: the listed skills, plus a router skill with one catalog file per
domain, as the [design](../plans/skill-router-design.md) describes. Then, in the
private directory:

```sh
python3 trial.py run tasks.json <router project> results-router --repeats 4 \
  --skip M3,M5 --ledger ledger-router.jsonl --max-sessions 140 --max-usd 12
python3 trial.py compare tasks.json results results-router --skip M3,M5
```
