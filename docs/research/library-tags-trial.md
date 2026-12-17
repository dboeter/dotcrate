# Trial: do local tags help people find and choose components?

## Protocol, fixed before the trial

This section was committed before the prototype was built and before any
search ran on the library. Later commits were only allowed to add results
below it. That history is not public.

**Library.** A private copy of the migrated personal library: 79
components, of which 46 are skills, 5 are agent definitions and 28 are
hooks. Two runtimes select skills with the same `all` list and a third has
a literal list. The library is personal, so this document gives tasks,
counts and neutral labels, and no component names. The names are in an
answer key that stays outside the repository. Its SHA-256 is
`3eb7dfb307ffdf37de485592d68c1aacac8fe73771dfdfe0327c570d718872ec`.

**Conditions.** Both use the Components screen of `dotcrate-ui` on the same
copy.

- *Search:* the text search and the existing filters for type and
  destination.
- *Tags:* the same screen with one more filter, a local tag. For each task
  the key fixes whether the person uses a tag or the search. They use a tag
  when the task names a subject that a tag covers.

**Tasks.** "One" means that the first correct component ends the task.
"All" means that the person needs every correct component, so they read the
whole path. The number of correct answers is in brackets.

| # | Decision | Needs | Search path: the texts typed, in order | Tag path |
| --- | --- | --- | --- | --- |
| 1 | What can check the facts in a document before I publish it? | one (2) | fact; check | as search |
| 2 | Something is broken. What helps me find the cause? | one (1) | broken; bug; debug | as search |
| 3 | What looks up the current documentation of a library? | one (1) | documentation; docs | as search |
| 4 | What did I borrow for writing? | all (1) | skills: writing; write | skills: writing |
| 5 | Which skills help me write text, borrowed or own? | all (3) | skills: writing; prose; text | skills: writing |
| 6 | Which skills turn an idea into a spec, tickets or a plan? | all (3) | skills: spec; ticket; plan | skills: planning |
| 7 | Which hooks protect me from leaked secrets and tampered input? | all (6) | hooks: secret; hidden; injection | hooks: safety |
| 8 | What carries the state of a session over to the next? | all (3) | session; handoff; compaction | session |
| 9 | What checks finished work before I push it? | all (6) | verify; review; test | checking |
| 10 | Which skills question me about a plan, and which do nearly the same? | all (3) | skills: interview; question | skills: planning |
| 11 | Which skills in the whole library do nearly the same? | all (10, in 3 groups) | skills, no text | as search |
| 12 | Which skills of the first runtime do I want in a second one that lacks them? | all (7) | skills, first runtime | as search |
| 13 | The same, but only skills that write or check text | all (3) | skills, first runtime: writing; text | skills, first runtime: writing; checking |
| 14 | Which skills hand work to the CLI of another runtime? | all (6) | skills: subagent; delegate | skills: delegation |
| 15 | Which hooks can block me? | all (7) | hooks: block | as search |
| 16 | Which hooks only connect another program that I install separately? | all (4) | hooks: install; program | hooks: integration |

**Correct answers.** A component is correct when its own name and
description say that it does what the task asks. For tasks 12 and 13 the
saved selection also has to lack it in the second runtime.

**Tags.** Eleven tags, each with one meaning, and at most two per
component: writing, planning, building, checking, research, delegation,
session, safety, setup, integration, talk. All 79 components are tagged by
hand, with 88 assignments. The tags were chosen after the tasks, by the same
author. That favours tags.

**Measured.** Per task and condition:

- *complete:* every needed component is in a result of the path. For "one",
  a correct component is.
- *rows:* the different components the person reads before they stop. They
  read each list from the top and know a correct component when they read
  it.
- *steps:* each text typed and each filter set is one step.
- *excerpts:* the lines of matching file text shown under those rows.

**Rule for keeping tags.** All three must hold:

1. *Benefit.* The tag condition completes at least 3 more of the 16 tasks
   than search. Or it completes no fewer and needs at least one third fewer
   rows over the tasks that both complete.
2. *No harm.* At most one task is complete with search and incomplete with
   tags.
3. *Upkeep.* Rule 1 still holds when the components added after the first
   import have no tags.

The trial also reports how many tasks it takes before the rows saved equal
the 79 components read once for tagging.

## Results

Run on 2026-12-17 in a browser against `dotcrate-ui`, first with a
prototype of the tag filter and again with the finished one. Both runs gave
the same numbers for search, for all components tagged, and for 7 components
untagged. The corrected run with 14 untagged (below) used the finished filter
only.

**Decision: tags are kept.** All three parts of the rule hold. Dependency and
maintenance indicators are not built (below).

| | Search | Tags, all 79 components tagged | Tags, the 14 later components untagged |
| --- | --- | --- | --- |
| Complete tasks, of 16 | 12 | 16 | 12 |
| Complete with search but not here | | 0 | 1 |
| Rows, over the tasks that both complete | | 165, search 332 | 157, search 295 |
| Steps, over the same tasks | | 19, search 28 | 17, search 24 |
| Excerpt lines under those rows | | 79, search 528 | 79, search 461 |

1. *Benefit* holds: 4 more complete tasks, and half the rows.
2. *No harm* holds: no task was lost.
3. *Upkeep* holds, but only just. The number of complete tasks is no longer
   higher than with search. The rule holds through its second half: no fewer
   tasks, and 47% fewer rows. Tasks 5, 9, 13 and 16 are then incomplete, and
   search completes task 5.

The first run of the upkeep condition left only 7 components untagged,
because it missed 7 that had been added in another repository. It completed
14 tasks. The table shows the corrected run, with all 14.

Per task ("found" counts correct components, and one is enough for tasks 1
to 3):

| # | Search: found | rows | steps | Tags: found | rows | steps |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | yes | 1 | 1 | same path | 1 | 1 |
| 2 | yes | 6 | 1 | same path | 6 | 1 |
| 3 | yes | 2 | 1 | same path | 2 | 1 |
| 4 | 1 of 1 | 37 | 3 | 1 of 1 | 5 | 2 |
| 5 | 3 of 3 | 37 | 4 | 3 of 3 | 5 | 2 |
| 6 | 3 of 3 | 44 | 4 | 3 of 3 | 11 | 2 |
| 7 | **4 of 6** | 8 | 4 | 6 of 6 | 10 | 2 |
| 8 | 3 of 3 | 46 | 3 | 3 of 3 | 7 | 1 |
| 9 | **4 of 6** | 61 | 3 | 6 of 6 | 11 | 1 |
| 10 | 3 of 3 | 28 | 3 | 3 of 3 | 11 | 2 |
| 11 | 10 of 10 | 46 | 1 | same path | 46 | 1 |
| 12 | 7 of 7 | 42 | 2 | same path | 42 | 2 |
| 13 | **2 of 3** | 35 | 4 | 3 of 3 | 9 | 4 |
| 14 | 6 of 6 | 20 | 3 | 6 of 6 | 6 | 2 |
| 15 | 7 of 7 | 23 | 2 | same path | 23 | 2 |
| 16 | **3 of 4** | 14 | 3 | 4 of 4 | 4 | 2 |

What the table shows:

- **Search is enough to find one known thing.** Tasks 1 to 3 took one step.
- **Search is weak for "everything about a subject".** A common word matches
  the text of many unrelated components. Other components that belong to the
  subject use another word, and then the person does not learn that one is
  missing.
- **Tags do nothing for three decisions:** comparing the whole library for
  near duplicates (11), what a second runtime lacks (12), and a question
  about one concrete word (15).

## Cost of tagging

- All 79 components had to be tagged by hand, once. Nothing in the files gives
  the tags away.
- Search needed 167 more rows than tags over the 12 tasks that both complete.
  Six of those used a tag, so a tag saved about 28 rows each time. Reading 79
  components once is therefore earned back after about 3 such tasks. Deciding
  on a tag takes more than reading a row, and that time was not measured.
- **New components** start without tags. In the month after the first import
  the library grew from 66 to 79 components: 14 were added and 1 was removed.
- **An override** keeps the tags. **Renaming the directory** of a component
  loses them, and the old entry stays behind until a person removes it. Git
  shows no such rename in that month, so how often it happens is unknown.

## Checks added after the results

These were not in the protocol. They did not decide whether to keep tags, but
they shaped how the feature works.

**Forgotten tags.** A component that nobody tagged is missing from every tag
without a sign. The trial was repeated 1,000 times with random components
untagged. The filter choice **No tags** repairs this when the person also
reads that list:

| Share untagged | Rule holds, tag only | Rule holds, tag and then **No tags** | Rows against search |
| --- | --- | --- | --- |
| 10% | 49% of runs | all runs | 0.58 |
| 20% | 12% | all runs | 0.65 |
| 30% | 2% | all runs | 0.74 |
| 50% | not run | all runs | 0.90 |

With the 14 later components untagged, reading **No tags** too completed all 16
tasks. It took 209 rows where search took 332, over the 12 tasks that search
completes. So the feature always offers that choice and its count.
This check assumes that tags are missing, not wrong. A wrong tag still hides
a component.

**Search in names and descriptions only.** This needs no tagging. It completed
11 tasks, one fewer than the full search. Over the 11 tasks that both
complete it needed 153 rows instead of 304. So it
removes as much noise as tags do, but it misses more. Complete tags beat it by
5 tasks. Tags without the 14 later components do not beat it by the rule
above: 1 more task and the same number of rows. It could become an option of
the search later.

## Limitations

- **No person took part.** The trial measures whether a component can be
  retrieved and how much there is to read. It does not show that people like
  tags, keep them up to date, or would choose the same words.
- **One author wrote everything:** the tasks, the correct answers, the search
  texts and the tags, after reading all names and descriptions. The tags came
  last. A person who tags without these tasks in mind will match them less
  well. This favours tags, and the trial cannot say by how much.
- **The share of tasks decides the size of the result.** Ten of the 16 tasks
  used a tag. A person who mostly looks up one known component gains nothing.
- The reader in the trial recognises each correct component at once, and
  always finishes the path. Search also looks worse because the person reads
  every match, where a real person might stop.
- One library with 79 components. A small library fits on a screen and needs
  no tags.

**What would overturn this.** Let the owner of a library, who has not seen this
document, tag it once. A week later, give them ten decisions of their own,
half with the tag filter hidden. Remove tags when they do not finish more
decisions or finish faster with them, when they do not open the filter by
themselves, or when after a month most new components still have no tags.

## Dependency and maintenance indicators

Assessed on paper against the same library. Nothing was built.

| Indicator | Decision it would support | Data it needs | Reliability in this library | Verdict |
| --- | --- | --- | --- | --- |
| A hook needs another hook | May I leave this one out? | `requires:` in `HOOK.md` | Good: 23 of 28 hooks declare it | Exists: the plan refuses a hook whose library is not selected |
| A skill or agent definition needs another one | Must I select that one too? | A declared dependency | None of the 51 declares one | Not built |
| The same, guessed from the text | As above | Names of other components in the text | Poor. 34 of 51 name another component, because many names are ordinary words. Written as a command (`/name`), 12 do, with 42 pairs. Most come from one component that lists the others, and some only say what not to use | Not built. The search already finds a name in the text |
| A source has a newer revision | Do I update? | A check of the source | Good | Exists: **Check for updates** |
| Time since the source last changed | Do I replace something abandoned? | Commit dates | The lock holds a pin and a commit title, no date. The 31 vendored components come from 3 repositories, so it says something about 3 repositories and not about a component. A finished skill can also be old and good | Not built |
| Version, status or "deprecated" | Do I stop using it? | Frontmatter | None of the 51 has such a field | Not built |
| Time since I reviewed or changed it | Do I look at it again? | Source history, or Git history of the config | Source history starts with the first recorded update; Git is optional for a config | Not built. No decision was found that it would change |
| Last or most used | Do I remove it? | Usage per runtime | DotCrate has no such data, and reading session files of a runtime is out of bounds | Not built |

Look at dependencies again when skills start to declare them. The runtimes'
formats would have to carry the field first.

## Tags beside the other ways to organize

Skill presets ([ADR 0022](../adr/0022-a-preset-names-one-skill-selection-that-runtimes-share.md))
were merged while this trial ran. They answer another question. A preset says
what a runtime gets, and it holds skills only. A tag says what a component is
for, covers every type and installs nothing. Presets do not filter the library,
so they had no condition of their own here.

[ADR 0023](../adr/0023-tags-are-finding-aids-in-their-own-file.md) decides where
tags live. The tests of "nothing else changes" are in
`internal/app/tags_test.go`: digests, approvals, the plan and its digest,
checks, status and selections stay the same with tags, with stale entries and
with a broken file. The same comparison of plan digest, component digests,
approvals and selections passed on the copy of the real library.

## Found on the way

Task 12 has a cheaper answer than tags. The destination filter can show what a
runtime has, but not what it lacks. Such a choice would have cut task 12 from
42 rows to 7. It was not built here.
