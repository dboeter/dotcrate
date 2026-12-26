<script lang="ts">
  import { ApiError, retryDelay, type Client } from "../api/client";
  import type { AddLine, Candidate } from "../api/types";
  import Dock from "../lib/Dock.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import type { AddDraft } from "../lib/adddraft.svelte";
  import type { LibraryView } from "../lib/libraryview.svelte";
  import { act, say } from "../lib/notice.svelte";
  import { listed } from "../lib/presets";
  import Report from "../lib/Report.svelte";
  import { href, isOpen } from "../lib/route";
  import { plural, typeName, unapproved } from "../lib/session";
  import type { View } from "../lib/view";

  // Borrow components from a repository: read what it offers, pick, add.
  // Nothing is written before the last step.
  let { client, view, library, draft }: { client: Client; view: View; library: LibraryView; draft: AddDraft } = $props();

  const browse = $derived(view.finished.browse?.browse ?? null);
  const failure = $derived(view.finished.browse?.error?.message ?? "");
  const busy = $derived(!!view.job || view.startingJob);
  const reading = $derived(view.job?.info?.kind === "browse");

  const picked = $derived(draft.picked);
  $effect.pre(() => {
    const id = browse?.id ?? "";
    if (id === draft.from) return;
    draft.from = id;
    draft.picked = [];
    draft.name = draft.filter = "";
    if (browse && !browse.source) [draft.url, draft.gitRef] = [browse.url, browse.gitRef];
  });

  $effect.pre(() => {
    if (reading || view.finished.browse) draft.failed = false;
  });

  const pickable = (c: Candidate) => !c.problem && !c.vendored;
  const candidates = $derived(browse?.candidates ?? []);
  const shown = $derived(candidates.filter((c) => [c.name, c.description, c.path.label].some((t) => t.toLowerCase().includes(draft.filter.trim().toLowerCase()))));
  const free = $derived(shown.filter(pickable));
  const paths = $derived(candidates.filter((c) => picked.includes(c.path.ref)).map((c) => c.path));

  // --- what an add would do, asked again whenever the picks, the name or the config change ---
  const inputs = $derived(JSON.stringify([browse?.id ?? "", draft.name.trim(), picked, view.shown]));
  let answer = $state.raw<{ inputs: string; lines: AddLine[]; error: string } | null>(null);
  const plan = $derived(answer?.inputs === inputs ? answer : null);
  $effect(() => {
    const [id, key, want, as] = [browse?.id, inputs, paths, draft.name.trim()];
    if (!id || !want.length || busy || plan) return;
    let late = false;
    const ask = () =>
      client.planAdd(id, as, want).then(
        (r) => {
          if (!late) answer = { inputs: key, lines: r.lines, error: "" };
        },
        (err: unknown) => {
          if (late) return;
          // these say nothing about the picks, so ask again
          if (err instanceof ApiError && ["busy", "stale", "offline"].includes(err.code)) timer = setTimeout(ask, retryDelay);
          else answer = { inputs: key, lines: [], error: err instanceof Error ? err.message : String(err) };
        },
      );
    let timer = setTimeout(ask, 120);
    return () => {
      late = true;
      clearTimeout(timer);
    };
  });
  const outcome = $derived.by(() => {
    if (!paths.length) return "";
    if (!plan) return "Checking…";
    if (plan.error) return plan.error;
    const sources = (extend: boolean) => [...new Set(plan.lines.filter((l) => l.extends === extend).map((l) => l.source))];
    const [creates, extend] = [sources(false), sources(true)];
    return [creates.length ? `creates source ${listed(creates)}` : "", extend.length ? `extends source ${listed(extend)}` : ""].filter(Boolean).join(" and ") || "nothing to add";
  });

  let preview = $state.raw<Candidate | null>(null);

  async function add() {
    const b = browse;
    // the add ends the offer, and with it the picks
    const added = plural(paths.length, "component");
    const target = plan?.lines[0]?.source ?? "";
    if (!b || !paths.length) return;
    let refused = false;
    await act("Add", () => client.add(b.id, draft.name.trim(), paths), undefined, () => (refused = true));
    if (refused) return;
    const error = client.finished.add?.error;
    draft.failed = !!error;
    if (error) {
      // the report stands on this screen
      if (!isOpen("add")) say(`Add failed: ${error.message}`, true);
      return;
    }
    if (isOpen("add")) {
      // the next choice is where the new ones go
      library.clear();
      library.query = "";
      library.origin = target;
      location.hash = href("components");
    }
    const waiting = client.state ? unapproved(client.state) : 0;
    say(`Added ${added}.`, false, waiting ? { label: `Review ${waiting}`, run: () => (location.hash = href("review")) } : null);
  }
</script>

<div class="page reading">
  <div class="head">
    <h1>Add from a repository</h1>
    <a class="push" href={href("sources")}>Back to sources</a>
  </div>

  <form
    class="ask"
    onsubmit={(e) => {
      e.preventDefault();
      void act("Read the repository", () => client.browse({ url: draft.url.trim(), gitRef: draft.gitRef.trim() }));
    }}
  >
    <label class="field">Git URL <input type="text" bind:value={draft.url} placeholder="https://github.com/owner/repo" /></label>
    <label class="field">Branch, tag or commit <input type="text" bind:value={draft.gitRef} placeholder="the default branch" /></label>
    <button type="submit" class:primary={!browse} disabled={!draft.url.trim() || busy}>Browse</button>
  </form>

  {#if draft.failed && view.finished.add}
    <div class="board pad"><Report result={view.finished.add} {client} {view} /></div>
  {/if}

  {#if reading}
    <p class="steel">Reading the repository…</p>
  {:else if failure}
    <p class="callout bad t">The repository could not be read: {failure}</p>
  {:else if browse}
    <div class="found">
      <p class="t">
        <strong>{browse.source || browse.url}</strong> at {browse.gitRef} <span class="steel">(<span class="mono">{browse.commit.slice(0, 10)}</span>)</span> offers {plural(candidates.length, "component")}.
        {#if browse.vendored.length}You already borrow from it, as {listed(browse.vendored)}.{/if}
      </p>
      {#if candidates.length > 8}<input type="search" placeholder="Filter by name or description" aria-label="Filter the offer" bind:value={draft.filter} />{/if}
      {#if free.length > 1}
        {@const all = free.every((c) => picked.includes(c.path.ref))}
        <button class="plain" onclick={() => draft.pick(free.map((c) => c.path.ref), !all)}>{all ? "Pick none" : `Pick all ${free.length}`}</button>
      {/if}
    </div>
    {#if !candidates.length}
      <p class="board empty">This repository holds no skills, agent definitions or hooks that DotCrate knows.</p>
    {:else}
      <ul class="board offer">
        {#each shown as c (c.path.ref)}
          <li class:off={!pickable(c)}>
            <input type="checkbox" class="crate {picked.includes(c.path.ref) ? 'add' : 'off'}" aria-label={`pick ${c.path.label}`} disabled={!pickable(c)} checked={picked.includes(c.path.ref)} onchange={(e) => draft.pick([c.path.ref], e.currentTarget.checked)} />
            <div class="what">
              <p><button class="plain name" onclick={() => (preview = c)}><span class="t">{c.name}</span></button> <span class="steel small">{typeName(c.type)}</span></p>
              <p class="steel t">{c.description}</p>
              {#if c.problem}<p class="bad small t">{c.problem}</p>{/if}
              {#if c.vendored}<p class="steel small t">Already in your config, from {c.vendored}</p>{/if}
            </div>
            <span class="mono steel t path">{c.path.label}</span>
          </li>
        {:else}
          <li class="steel">Nothing matches this filter.</li>
        {/each}
      </ul>
    {/if}
  {:else}
    <p class="steel intro">DotCrate reads the repository and shows what it offers. Your config stays as it is until you add something, and what you add needs your review before it installs.</p>
  {/if}
</div>

{#if browse && !busy}
  <Dock {client} {view}>
    <p class="say" data-testid="plan">
      {#if paths.length}{plural(paths.length, "component")} picked: <span class="aside t">{outcome}</span>{:else}Pick what you want to borrow.{/if}
    </p>
    <div class="do">
      <label class="as">Source name <input type="text" bind:value={draft.name} placeholder={browse.name} /></label>
      <button class="primary" disabled={!paths.length || !plan || !!plan.error || !plan.lines.length} onclick={add}>{paths.length ? `Add ${plural(paths.length, "component")}` : "Add"}</button>
    </div>
  </Dock>
{:else}
  <Dock {client} {view} />
{/if}

{#if preview}
  <Drawer title={preview.name} path={preview.path.label} onclose={() => (preview = null)}>
    <pre>{preview.preview}</pre>
  </Drawer>
{/if}

<style>
  .ask {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 260px) auto;
    gap: 12px;
    align-items: end;
    margin-bottom: 18px;
  }
  .found {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 20px;
    margin-bottom: 10px;
  }
  .found p {
    flex: 1 1 380px;
  }
  .intro {
    max-width: 70ch;
  }
  .offer {
    margin: 0;
    padding: 4px 16px;
    list-style: none;
  }
  .offer li {
    display: grid;
    grid-template-columns: 26px minmax(0, 1fr) minmax(0, 260px);
    gap: 14px;
    padding: 11px 0;
    border-top: 1px solid var(--seam);
  }
  .offer li:first-child {
    border-top: none;
  }
  .offer .crate {
    cursor: pointer;
  }
  .offer .crate:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .name {
    font-weight: 500;
  }
  .off .name {
    color: var(--steel);
  }
  .path {
    text-align: right;
  }
  .as {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--rail-steel);
  }
  .as input {
    width: 170px;
  }
  pre {
    line-height: 19px;
  }
  @media (max-width: 720px) {
    .ask {
      grid-template-columns: minmax(0, 1fr);
    }
    .offer li {
      grid-template-columns: 26px minmax(0, 1fr);
      gap: 2px 14px;
    }
    .path {
      grid-column: 2;
      text-align: left;
    }
  }
</style>
