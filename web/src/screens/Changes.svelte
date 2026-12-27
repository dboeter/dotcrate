<script lang="ts">
  import type { Client } from "../api/client";
  import type { DiffResponse, Ref, Runtime, State, Verdict } from "../api/types";
  import { byOutcome, outcome, shortName, titleOf, type Change, type FileEffect, type Place } from "../lib/changes";
  import Diff from "../lib/Diff.svelte";
  import { act, say } from "../lib/notice.svelte";
  import Path from "../lib/Path.svelte";
  import { presetUse } from "../lib/presets";
  import { Rest } from "../lib/rest.svelte";
  import { href } from "../lib/route";
  import { canReview, capital, needsReview, plural, shortPaths, typeName, typesOf } from "../lib/session";
  import { regainFocus } from "../lib/trap";
  import type { View } from "../lib/view";

  // Everything the next install does, by runtime, and nothing else. What
  // can replace or remove something names each file; new components need
  // only their names.
  let { client, view, session, changes, onown }: {
    client: Client;
    view: View;
    session: State;
    changes: Change[];
    /** Called when the reader changed the plan from this list. */
    onown: () => void;
  } = $props();

  const verbs: Record<Change["effect"], string> = {
    add: "Goes in", change: "Changes", remove: "Comes out", keep: "Stays", gone: "Already gone", blocked: "Stops the install",
  };

  interface Group {
    /** The runtime, or what the files are when no runtime reads them. */
    title: string;
    place: Place;
    rt: Runtime | undefined;
    rows: Change[];
    /** New components by type, when there are so many that a row for each says nothing more. */
    fresh: { name: string; changes: Change[] }[];
    /** Files that are not there any more, of which install only drops the record. */
    gone: number;
  }
  const order: Change["effect"][] = ["blocked", "change", "remove", "keep", "add"];
  const groups = $derived.by<Group[]>(() => {
    const types = typesOf(session);
    const under = (c: Change) => titleOf(c.place, c.runtime);
    return [...new Set(changes.map(under))].map((title) => {
      const here = changes.filter((c) => under(c) === title);
      const added = here.filter((c) => c.type && c.effect === "add");
      const fresh = added.length > 6 ? added : [];
      return {
        title,
        place: here[0]?.place ?? "runtime",
        rt: session.runtimes.find((r) => r.name === title),
        rows: here.filter((c) => !fresh.includes(c) && c.effect !== "gone").sort((a, b) => order.indexOf(a.effect) - order.indexOf(b.effect)),
        fresh: types
          .map((t) => ({ t, changes: fresh.filter((c) => c.type === t) }))
          .filter((g) => g.changes.length)
          .map((g) => ({ name: `${plural(g.changes.length, typeName(g.t), typeName(g.t, 2))} ${g.changes.length === 1 ? "goes" : "go"} in`, changes: g.changes })),
        gone: here.filter((c) => c.effect === "gone").reduce((n, c) => n + c.files.length, 0),
      };
    });
  });

  const component = (c: Change) => session.components.find((x) => x.id === c.componentId);
  /** Why its approval still keeps it out; empty when it does not. */
  const waits = (c: Change) => {
    const it = component(c);
    if (!it || !needsReview(it)) return "";
    return canReview(it) ? "Needs your review first" : "Cannot be approved";
  };
  const edited = $derived(session.status.filter((v) => v.edited).length);
  const canAdopt = $derived(session.status.some((v) => v.adoptable));
  const same = $derived(session.status.filter((v) => v.code === "OK").length);
  const prefixes = $derived(shortPaths(session));

  // --- one comparison, under its file ---
  let diff = $state.raw<{ of: string; d: DiffResponse } | null>(null);
  const shown = $derived(diff?.d.revision === view.shown ? diff : null);
  const idOf = (v: Verdict) => `${v.destination.ref} ${v.key}`;
  async function compare(v: Verdict) {
    if (shown?.of === idOf(v)) {
      diff = null;
      return;
    }
    const d = await act("Compare", () => client.diff(v.destination));
    if (d && client.isShown(d.revision)) diff = { of: idOf(v), d };
  }

  // the next file moves up to the place of the one that was adopted
  const rest = new Rest();
  async function adopt(dest: Ref) {
    const r = await act("Adopt", () => client.adopt(dest));
    if (r) {
      say(`Copied into your config, as ${r.written}.`);
      onown();
    }
    regainFocus();
  }
</script>

{#snippet file(c: Change, f: FileEffect)}
  {@const v = f.verdict}
  <li data-testid="entry">
    <div class="row">
      {#if c.type}<span class="mono t">{shortName(v)}</span>{:else if !c.name}<Path label={v.destination.label} {prefixes} />{/if}
      {#if v.key}<span class="mono t">{`key ${v.key}`}</span>{/if}
      <span class="steel small t" class:bad={f.effect === "blocked"}>{c.name && !c.type && !v.key ? capital(outcome(v)) : outcome(v)}</span>
      {#if f.effect !== "blocked" && f.effect !== "gone"}<button class="compact" aria-expanded={shown?.of === idOf(v)} onclick={() => compare(v)}>Compare</button>{/if}
      {#if v.adoptable}<button class="compact" disabled={!!view.job} aria-disabled={rest.on} onclick={() => rest.once(() => adopt(v.destination))}>Adopt</button>{/if}
    </div>
    {#if shown?.of === idOf(v)}<Diff files={shown.d.files} bare />{/if}
  </li>
{/snippet}

{#snippet name(c: Change)}
  {#if component(c)}<a class="name t" href={href("components", c.componentId)}>{c.name}</a>{:else}<span class="t name">{c.name}</span>{/if}
{/snippet}

{#if edited}
  <p class="steel intro">
    {`${plural(edited, "installed file was", "installed files were")} edited in a runtime, and the next install replaces ${edited === 1 ? "it" : "them"}.`}{canAdopt ? " Adopt copies an edit into your config, so that it stays." : ""}
  </p>
{/if}

{#each groups as g (g.title)}
  <section class="board pad" aria-label={g.title} data-testid="runtime-changes">
    <header>
      <h2 class:stencil={g.place === "runtime"}>{g.title}</h2>
      {#if g.place === "elsewhere"}<span class="steel small">DotCrate installed them earlier, where no runtime looks now.</span>{/if}
      {#if g.rt && !g.rt.installed}<span class="steel small">There is no {g.title} folder in your home directory yet.</span>{/if}
      {#if g.rt?.lists.skills?.preset}<span class="steel small">Skills: {presetUse(session, g.rt, "skills")}</span>{/if}
    </header>

    {#if g.rows.length}
      <ul>
        {#each g.rows as c (c.key)}
          <li class="item" data-testid="change">
            <span class="crate {c.effect}" aria-hidden="true"></span>
            <span class="verb" class:bad={c.effect === "blocked"}>{verbs[c.effect]}</span>
            <div class="what">
              {#if c.name}
                <p>
                  {@render name(c)}
                  {#if c.type}<span class="steel small">{typeName(c.type)}</span>{/if}
                  {#if waits(c)}<a class="small" href={href("review", c.componentId)}>{waits(c)}</a>{/if}
                </p>
              {/if}
              <ul class="files">
                {#each byOutcome(c.files) as run (run.text)}
                  {#if run.files.length > 4 || (c.type && c.effect === "add")}
                    <li>
                      <details>
                        <summary>{plural(run.files.length, "file")}: {run.text}</summary>
                        <ul class="files">{#each run.files as f (idOf(f.verdict))}{@render file(c, f)}{/each}</ul>
                      </details>
                    </li>
                  {:else}
                    {#each run.files as f (idOf(f.verdict))}{@render file(c, f)}{/each}
                  {/if}
                {/each}
              </ul>
            </div>
          </li>
        {/each}
      </ul>
    {/if}

    {#each g.fresh as { name: heading, changes: fresh } (heading)}
      <div class="fresh">
        <h3>{heading}</h3>
        <ul>
          {#each fresh as c (c.key)}
            <li data-testid="change">
              <span class="crate add" aria-hidden="true"></span>
              <div>
                {@render name(c)}
                <span class="steel small">{plural(c.files.length, "file")}</span>
                {#if waits(c)}<a class="small" href={href("review", c.componentId)}>{waits(c)}</a>{/if}
              </div>
            </li>
          {/each}
        </ul>
      </div>
    {/each}

    {#if g.gone}<p class="steel small">{plural(g.gone, "file")} {g.gone === 1 ? "is" : "are"} already gone. Install only drops the record.</p>{/if}
  </section>
{/each}

{#if session.planError}
  <p class="board empty">Your config has an error, so there is no plan to show. <a href={href("install", "checks")}>See the error</a></p>
{:else if !changes.length}
  <div class="board pad settled">
    {#if same}
      <h2>Nothing to install</h2>
      <p>All {plural(same, "installed file")} match your config. <a href={href("install", "files")}>See the files</a></p>
    {:else}
      <h2>Nothing selected yet</h2>
      <p>Choose which runtime each component goes to. The next install then shows here. <a href={href("components")}>Choose components</a></p>
    {/if}
  </div>
{:else if same}
  <p class="steel">{plural(same, "other file")} {same === 1 ? "stays as it is" : "stay as they are"}. <a href={href("install", "files")}>See all files</a></p>
{/if}

<style>
  .intro {
    max-width: 80ch;
    margin-bottom: 12px;
  }
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
    margin-bottom: 16px;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 2px 16px;
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  /* the mark and its word form a column to scan, what they are about another */
  .item {
    display: grid;
    grid-template-columns: 26px 120px minmax(0, 1fr);
    gap: 4px 12px;
    padding: 11px 0;
    border-top: 1px solid var(--seam);
  }
  .name {
    margin-right: 6px;
    font-weight: 500;
  }
  .files > li {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    padding: 5px 0 0;
  }
  /* without a name above them, the files start on the line of the word */
  .files:first-child > li:first-child {
    padding-top: 0;
  }
  .files .row {
    gap: 4px 12px;
  }
  summary {
    width: max-content;
    max-width: 100%;
    color: var(--link);
    font-size: var(--small);
    cursor: pointer;
  }
  .verb {
    font-weight: 500;
  }
  .fresh {
    display: grid;
    gap: 8px;
    padding-top: 11px;
    border-top: 1px solid var(--seam);
  }
  .fresh ul {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 250px), 1fr));
    gap: 9px 20px;
  }
  .fresh li {
    display: grid;
    grid-template-columns: 26px minmax(0, 1fr);
    gap: 10px;
  }
  .settled {
    display: grid;
    gap: 6px;
  }
  @media (max-width: 720px) {
    .item {
      grid-template-columns: 26px minmax(0, 1fr);
    }
    .what {
      grid-column: 1 / -1;
    }
  }
</style>
