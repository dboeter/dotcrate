<script lang="ts">
  import { untrack } from "svelte";
  import type { Client } from "../api/client";
  import type { Component, DiffResponse, Ref, Runtime, SearchMatch, State } from "../api/types";
  import { shortName, type Change, type Effect } from "../lib/changes";
  import Diff from "../lib/Diff.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import FileAtLine from "../lib/FileAtLine.svelte";
  import { cellText, type Cell } from "../lib/grid";
  import Icon from "../lib/Icon.svelte";
  import type { SameNames } from "../lib/library";
  import { act } from "../lib/notice.svelte";
  import { whySelected } from "../lib/presets";
  import { href } from "../lib/route";
  import { capital, errorsIn, needsReview, plural, typeName } from "../lib/session";
  import { byTag } from "../lib/tags";
  import { regainFocus, trap } from "../lib/trap";
  import type { View } from "../lib/view";
  import NameNotes from "./NameNotes.svelte";
  import TagEditor from "./TagEditor.svelte";

  // Everything about one component. On a wide window it stands beside the
  // list, which stays usable; on a narrow one it covers the page.
  let { client, view, session, component: c, runtimes, cell, changes, names, namesKnown, place, docked, ontoggle, onown, onclose }: {
    client: Client;
    view: View;
    session: State;
    component: Component;
    /** The runtimes with a column, and those nothing uses. */
    runtimes: { shown: Runtime[]; idle: Runtime[] };
    cell: (c: Component, runtime: string) => Cell;
    changes: Change[];
    names: SameNames;
    namesKnown: boolean;
    /** The place a search found, to open the file at. */
    place: { match: SearchMatch; query: string } | null;
    docked: boolean;
    ontoggle: (rt: Runtime, c: Component, box: HTMLInputElement) => void;
    /** Leaves the place a search found for the component's own file. */
    onown: () => void;
    onclose: () => void;
  } = $props();

  // --- the file ---
  // The component's own file, or the one a search found a match in.
  const wanted = $derived(place?.match.path ?? c.preview);
  let file = $state.raw<{ ref: string; content: string; error: string } | null>(null);
  const shown = $derived(file?.ref === wanted.ref ? file : null);
  $effect(() => {
    const path = wanted;
    // an edit of the config can change the file too; a running job would refuse the read
    void view.shown;
    if (view.job) return;
    let late = false;
    client.file(path).then(
      (f) => {
        if (!late) file = { ref: path.ref, content: f.content, error: "" };
      },
      (err: unknown) => {
        if (!late && untrack(() => file?.ref) !== path.ref) file = { ref: path.ref, content: "", error: err instanceof Error ? err.message : String(err) };
      },
    );
    return () => (late = true);
  });

  // --- what differs on a runtime ---
  const filesOn = (runtime: string) => changes.find((x) => x.runtime === runtime && x.componentId === c.id)?.files ?? [];
  const word: Record<Effect, string> = { add: "new", replace: "differs", remove: "goes", keep: "edited, stays", gone: "already gone", blocked: "cannot be handled" };
  let diff = $state.raw<{ path: string; d: DiffResponse } | null>(null);
  const openDiff = $derived(diff && diff.d.revision === view.shown ? diff : null);
  async function showDiff(dest: Ref) {
    const d = await act("Compare", () => client.diff(dest));
    if (d && client.isShown(d.revision)) diff = { path: dest.label, d };
  }

  // --- the installed name ---
  const override = $derived(session.overrides.find((o) => o.key.ref === c.key.ref)?.installed ?? "");
  let rename = $state("");
  let nameField = $state<HTMLInputElement | null>(null);
  $effect.pre(() => {
    void c.id;
    rename = untrack(() => override);
  });
  async function setName() {
    const name = rename.trim();
    await act("Rename component", () => client.setOverride(c.key, name));
    regainFocus(nameField);
  }

  const blocking = $derived(needsReview(c));
  /** A refusal already names the error that is its reason. */
  const errors = $derived(c.approval === "refused" ? [] : errorsIn(session, c));
  const pins = $derived(c.pins.join(", "));
</script>

{#snippet slot(rt: Runtime)}
  {@const state = cell(c, rt.name)}
  {@const files = filesOn(rt.name)}
  <li>
    {#if state === "unsupported"}
      <span class="never" aria-hidden="true">–</span>
      <div><span class="stencil">{rt.name}</span> <span class="steel small">takes no {typeName(c.type, 2)}</span></div>
    {:else}
      <input
        type="checkbox"
        class="crate {state}"
        id={`on-${rt.name}`}
        aria-describedby={`state-${rt.name}`}
        aria-disabled={!!view.job}
        checked={c.runtimes[rt.name] === "included"}
        onclick={(e) => view.job && e.preventDefault()}
        onchange={(e) => ontoggle(rt, c, e.currentTarget)}
      />
      <div>
        <label class="stencil" for={`on-${rt.name}`}>{rt.name}</label>
        <span class="steel small" id={`state-${rt.name}`}>
          {cellText[state]}{#if c.runtimes[rt.name] === "included"}. {whySelected(session, rt, c.type)}{/if}{#if !rt.installed}. No {rt.name} folder on this machine{/if}
        </span>
        {#if files.length && state !== "add"}
          <ul class="files">
            {#each files as f (`${f.verdict.destination.ref} ${f.verdict.key}`)}
              <li><button class="plain small" title="See what the next install changes in it" onclick={() => showDiff(f.verdict.destination)}><span class="mono t">{shortName(f.verdict.destination.label, c.installed.label)}</span></button> <span class="steel small">{word[f.effect]}</span></li>
            {/each}
          </ul>
        {:else if files.length}
          <span class="steel small">({plural(files.length, "file")})</span>
        {/if}
      </div>
    {/if}
  </li>
{/snippet}

{#if !docked}<button class="scrim" tabindex="-1" aria-label="Close details" onclick={onclose}></button>{/if}
<svelte:element
  this={docked ? "aside" : "div"}
  class="details"
  class:docked
  data-testid="details"
  role={docked ? "complementary" : "dialog"}
  aria-modal={docked ? undefined : "true"}
  aria-label={`Details of ${c.installed.label}`}
  use:trap={{ active: !docked, onclose }}
  onkeydown={(e: KeyboardEvent) => docked && e.key === "Escape" && onclose()}
>
  <div class="top">
    <div>
      <h2 class="t">{c.installed.label}</h2>
      <p class="steel small">
        {capital(typeName(c.type))}{#if c.vendored}, borrowed from <span class="t">{c.source || c.origin}</span>{:else}, your own{/if}{#if c.installed.label !== c.name}. Ships as <span class="t">{c.name}</span>{/if}
      </p>
    </div>
    <button class="icon" data-autofocus aria-label="Close details" onclick={onclose}><Icon name="close" /></button>
  </div>

  <div class="body">
    {#if c.description}<p class="t">{c.description}</p>{/if}

    {#if c.approval === "refused"}
      <div class="callout" class:bad={blocking}>
        <p>It cannot be approved, and {blocking ? "that blocks" : "selecting it would block"} install: <span class="t">{c.refused}</span></p>
        <p><a href={href("review", c.id)}>Read the refusal</a></p>
      </div>
    {:else if blocking}
      <div class="callout">
        <p>It needs your review, and that blocks install.</p>
        <p><a class="button" href={href("review", c.id)}>Review it</a></p>
      </div>
    {/if}
    {#if errors.length}
      <div class="callout bad" data-testid="errors">
        <p>{errors.length === 1 ? "This error blocks" : "These errors block"} install:</p>
        {#each errors as f, i (i)}<p class="small"><span class="t">{f.message}</span> <span class="mono steel t">{f.path && shortName(f.path.label, c.name)}</span></p>{/each}
        <p><a href={href("install", "checks")}>See all checks</a></p>
      </div>
    {/if}
    <NameNotes component={c} {names} {namesKnown} />

    <section>
      <h3>Runtimes</h3>
      <ul class="runtimes">
        {#each runtimes.shown as rt (rt.name)}{@render slot(rt)}{/each}
      </ul>
      {#if runtimes.idle.length}
        <details>
          <summary class="small">{plural(runtimes.idle.length, "more runtime")}, not in use</summary>
          <ul class="runtimes">
            {#each runtimes.idle as rt (rt.name)}{@render slot(rt)}{/each}
          </ul>
        </details>
      {/if}
    </section>

    {#if c.vendored}
      <section>
        <h3>Source</h3>
        <p class="small">
          {#if pins}Pinned at <span class="mono t">{pins}</span>{:else}Not pinned{/if}
        </p>
        <p class="small">
          {#if c.approval === "approved"}You approved these files. <a href={href("review", c.id)}>Look at them again</a>
          {:else if c.approval === "needs-review" && !blocking}You have not approved these files. That is needed once a runtime selects it.{/if}
        </p>
      </section>
    {/if}

    <section>
      <h3>Installed name</h3>
      <form
        class="row"
        onsubmit={(e) => {
          e.preventDefault();
          void setName();
        }}
      >
        <input type="text" aria-label="Installed name" bind:this={nameField} bind:value={rename} placeholder={c.name} />
        <button type="submit" disabled={!!view.job || rename.trim() === override}>{rename.trim() || !override ? "Rename" : "Use its own name"}</button>
      </form>
    </section>

    {#key c.id}<TagEditor {client} {view} component={c} known={byTag(session.components)} />{/key}

    <section>
      <h3><span class="t">{place?.match.file ?? shortName(c.preview.label, c.name)}</span></h3>
      {#if place?.match.path}<button class="plain small" onclick={onown}>Show its own file</button>{/if}
      {#if !shown}
        <p class="steel small">{view.job ? "Shown when the running task ends." : "Reading the file…"}</p>
      {:else if shown.error}
        <p class="bad small t">{shown.error}</p>
      {:else if place}
        <FileAtLine content={shown.content} line={place.match.line} query={place.query} />
      {:else}
        <pre>{shown.content}</pre>
      {/if}
    </section>
  </div>
</svelte:element>

{#if openDiff}
  <Drawer title="What the next install changes" path={openDiff.path} onclose={() => (diff = null)}>
    <Diff files={openDiff.d.files} from="the file as it is installed" to="what the next install leaves" bare />
  </Drawer>
{/if}

<style>
  .scrim,
  .scrim:hover:not(:disabled) {
    position: fixed;
    inset: 0;
    z-index: 30;
    border: none;
    border-radius: 0;
    background: var(--scrim);
    cursor: default;
  }
  .details {
    position: fixed;
    inset: 0 0 0 auto;
    z-index: 31;
    width: min(460px, 100vw);
    display: flex;
    flex-direction: column;
    background: var(--board);
  }
  .details.docked {
    position: sticky;
    inset: auto;
    top: calc(var(--rail-h) + 12px);
    z-index: 1;
    width: auto;
    max-height: calc(100dvh - var(--rail-h) - var(--dock-h) - 24px);
    border-radius: var(--round);
  }
  .top {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 10px;
    padding: 14px 10px 10px 18px;
    border-bottom: 1px solid var(--seam);
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 14px 18px 22px;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    gap: 18px;
  }
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
    justify-items: start;
  }
  .callout {
    display: grid;
    gap: 8px;
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .runtimes {
    width: 100%;
    display: grid;
    gap: 9px;
  }
  .runtimes > li {
    display: grid;
    grid-template-columns: 26px minmax(0, 1fr);
    gap: 12px;
  }
  .runtimes .crate {
    margin-top: 2px;
    cursor: pointer;
  }
  .runtimes label {
    cursor: pointer;
  }
  details {
    width: 100%;
  }
  summary {
    width: max-content;
    margin: 2px 0 9px;
    color: var(--link);
    cursor: pointer;
  }
  .stencil {
    margin-right: 6px;
  }
  .never {
    text-align: center;
    color: var(--steel);
  }
  .files {
    margin-top: 3px;
  }
  form {
    width: 100%;
    flex-wrap: nowrap;
  }
  form input {
    flex: 1;
    min-width: 0;
  }
  pre {
    width: 100%;
    line-height: 19px;
  }
</style>
