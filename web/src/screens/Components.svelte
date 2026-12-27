<script lang="ts">
  import { tick, untrack } from "svelte";
  import type { Client } from "../api/client";
  import type { Component, ComponentType, Ref, Runtime, SearchMatch, State } from "../api/types";
  import { changesOf } from "../lib/changes";
  import Dock from "../lib/Dock.svelte";
  import { cellsOf, shownRuntimes } from "../lib/grid";
  import { overridesApply, sameNames } from "../lib/library";
  import type { LibraryView, Show } from "../lib/libraryview.svelte";
  import { nextStep } from "../lib/next";
  import { act, say } from "../lib/notice.svelte";
  import { LibrarySearch } from "../lib/search.svelte";
  import { canReview, typeName, typesOf } from "../lib/session";
  import { gap, sideOf } from "../lib/shape";
  import { matchesTag, untagged } from "../lib/tags";
  import { regainFocus } from "../lib/trap";
  import type { View } from "../lib/view";
  import Filters from "./Filters.svelte";
  import Grid, { type Offer } from "./Grid.svelte";
  import Inspector from "./Inspector.svelte";
  import PresetToggle from "./PresetToggle.svelte";
  import SearchStatus from "./SearchStatus.svelte";
  import Start from "./Start.svelte";
  import TagNotes from "./TagNotes.svelte";

  let { client, view, session, library }: { client: Client; view: View; session: State; library: LibraryView } = $props();

  const types = $derived(typesOf(session));
  const changes = $derived(changesOf(session));
  const cell = $derived(cellsOf(changes, !session.planError));
  const runtimes = $derived(shownRuntimes(session, library.kept));
  $effect.pre(() => {
    const names = runtimes.shown.map((r) => r.name);
    if (names.some((n) => !library.kept.includes(n))) library.kept = [...new Set([...library.kept, ...names])];
  });
  const columns = $derived(library.idle ? session.runtimes : runtimes.shown);

  // --- search ---
  // Names match at once, from the state. The files are searched in the
  // server; its hits join the list when they arrive. Both only narrow the
  // list: the reviews and the plan come from the whole session.
  const typed = $derived(library.query.trim());
  const search = untrack(() => (library.search ??= new LibrarySearch(client)));
  // its own value: the view is a new object on every event of the client
  const revision = $derived(view.shown);
  $effect(() => {
    const text = library.query;
    const at = revision;
    untrack(() => search.want(text, at));
  });
  $effect(() => () => search.stop());
  const hits = $derived(new Map(search.result?.hits.map((h) => [h.id, h])));
  const namesOf = $derived(sameNames(session.components));
  const namesKnown = $derived(overridesApply(session));
  const has = (...texts: string[]) => texts.some((t) => t.toLowerCase().includes(typed.toLowerCase()));
  const matches = (c: Component) => !typed || hits.has(c.id) || has(c.installed.label, c.name, c.origin, c.description);

  // --- filters ---
  // one on a type, an origin or a tag that left the config filters nothing
  const type = $derived(types.includes(library.type) ? library.type : "");
  const origins = $derived([...new Set([...session.components.map((c) => c.origin), ...session.updates.filter((u) => u.id && !u.postponed).map((u) => u.source.label)])].sort());
  const origin = $derived(origins.includes(library.origin) ? library.origin : "");
  const tag = $derived(library.tag === untagged || session.components.some((c) => c.tags.includes(library.tag)) ? library.tag : "");
  const filtered = $derived(!!(type || library.show || library.runtime || origin || tag));
  const changing = $derived(new Set(changes.map((c) => c.componentId)));
  const keeps: Record<Show, (c: Component) => boolean> = {
    "": () => true,
    review: canReview,
    refused: (c) => c.selected && c.approval === "refused",
    update: (c) => !!c.update,
    change: (c) => changing.has(c.id),
    unused: (c) => !c.selected,
  };
  // a component on its way out of a runtime still belongs to it, so the row a click empties stays put
  const goesTo = (c: Component, runtime: string) => !runtime || !["off", "unsupported"].includes(cell(c, runtime));
  const rows = $derived(
    session.components
      .filter((c) => (!type || c.type === type) && keeps[library.show](c) && goesTo(c, library.runtime) && (!origin || c.origin === origin) && matchesTag(c, tag) && matches(c))
      .sort((a, b) => a.installed.label.localeCompare(b.installed.label)),
  );
  const offered = $derived<Offer[]>(
    session.updates.filter((u) => !u.postponed).flatMap((update) => update.components.filter((c) => c.change === "added").map((component) => ({ update, component }))),
  );
  const offers = $derived(
    offered
      .filter(({ update }) => ["", "update"].includes(library.show) && (!origin || update.source.label === origin) && (!tag || tag === untagged))
      .filter(({ component: c }) => (!type || c.type === type) && (!library.runtime || c.destinations.includes(library.runtime)) && has(c.key.label)),
  );
  const hidden = $derived(typed ? session.components.filter(matches).length - rows.length : 0);

  // --- details ---
  let width = $state(window.innerWidth);
  /** How wide the details are beside the list; 0 when they cover it. */
  const side = $derived(sideOf(width, columns.length));
  const open = $derived(session.components.find((c) => c.id === library.open) ?? null);
  /** The place a search found, which the details open at. */
  let place = $state.raw<{ id: string; match: SearchMatch; query: string } | null>(null);

  /** Beside the details the rows are narrower, and some are higher: the row in use stays where it is. */
  async function inPlace(id: string, change: () => void) {
    const top = () => document.querySelector(`[data-id="${CSS.escape(id)}"]`)?.getBoundingClientRect().top;
    const before = top();
    change();
    await tick();
    const after = top();
    if (before !== undefined && after !== undefined) window.scrollBy({ top: after - before, behavior: "instant" });
  }

  function details(c: Component, match: SearchMatch | null = null) {
    void inPlace(c.id, () => {
      library.open = c.id;
      place = match ? { id: c.id, match, query: search.result?.query ?? "" } : null;
    });
  }

  async function closeDetails() {
    const id = library.open;
    await inPlace(id, () => {
      library.open = "";
      place = null;
    });
    // beside the list no trap hands the focus back, nor does one that opened with the screen
    if (side || document.activeElement === document.body) nameOf(id)?.focus();
    // a filter can have taken the row away since
    regainFocus();
  }

  const nameOf = (id: string) => document.querySelector<HTMLElement>(`[data-name="${CSS.escape(id)}"]`);
  $effect(() => {
    if (!library.sought) return;
    // the address asks for this one, whatever the list was narrowed to
    if (open && !rows.includes(open)) {
      library.clearAll();
      return;
    }
    const name = nameOf(library.sought);
    name?.scrollIntoView({ block: "center" });
    name?.focus({ preventScroll: true });
    library.sought = "";
  });

  // --- edits: each one is saved at once ---
  /** A click on a runtime that uses a preset, waiting for the choice of what to change. */
  let asking = $state.raw<{ runtime: string; preset: string; component: Component; on: boolean } | null>(null);

  async function toggle(rt: Runtime, c: Component, box: HTMLInputElement) {
    const on = box.checked;
    const preset = rt.lists[c.type]?.preset;
    if (preset) {
      box.checked = !on;
      asking = { runtime: rt.name, preset, component: c, on };
      return;
    }
    const saved = await act(`${on ? "Select" : "Deselect"} ${c.installed.label}`, () => client.toggleSelection(rt.name, c.type, c.installed, on));
    if (!saved) box.checked = c.runtimes[rt.name] === "included";
  }

  /** Puts a runtime's list back as it was when this was called. */
  function undoOf(rt: Runtime, t: ComponentType) {
    const list = rt.lists[t];
    const names = (refs: Ref[]) => refs.map((r) => ({ ref: r.ref }));
    return () =>
      void act("Undo", () => {
        if (list?.mode === "all") return client.setExclude(rt.name, t, () => names(list.exclude));
        return client.setList(rt.name, t, () => (list?.mode === "list" ? names(list.names) : null));
      });
  }

  async function selectAll(rt: Runtime, t: ComponentType) {
    const undo = undoOf(rt, t);
    if (await act(`Select all ${typeName(t, 2)} on ${rt.name}`, () => client.setExclude(rt.name, t, () => []))) {
      say(`${rt.name} now takes all ${typeName(t, 2)}, new ones too.`, false, { label: "Undo", run: undo });
    }
  }

  async function selectNone(rt: Runtime, t: ComponentType) {
    const undo = undoOf(rt, t);
    if (await act(`Clear the ${typeName(t, 2)} of ${rt.name}`, () => client.setList(rt.name, t, () => []))) {
      say(`${rt.name} takes no ${typeName(t, 2)} now.`, false, { label: "Undo", run: undo });
    }
  }

  const step = $derived(nextStep(session));
</script>

{#if !session.components.length && !offered.length}
  <div class="page">
    <h1>Components</h1>
    <Start configDir={session.configDir} />
  </div>
{:else}
  <div class="page">
    <Filters {session} {library} {types} {type} {origins} {origin} {tag} {filtered} />
    <TagNotes {client} {view} tags={session.tags} />
    {#if typed}
      <SearchStatus {search} {session} shown={rows.length + offers.length} {hidden} waiting={!!view.job} onshowall={() => library.clear()} />
    {/if}

    <div class="work" class:split={open && side} style:grid-template-columns={open && side ? `minmax(0, 1fr) ${side}px` : undefined} bind:clientWidth={width}>
      <div class="list" id="components-panel" role="tabpanel" aria-labelledby={`type-${type}`}>
        {#if !rows.length && !offers.length}
          <div class="board empty">
            <p>
              {#if typed && search.pending}No names match so far. The files are still being searched.
              {:else if typed}No component matches this search{filtered ? " and the filters" : ""}.
              {:else}No component matches these filters.{/if}
            </p>
            <button class="plain" onclick={() => library.clearAll()}>Clear {typed ? "the search and filters" : "the filters"}</button>
          </div>
        {:else}
          <Grid
            {session} room={open && side ? width - side - gap : width} {rows} {offers} {types} {columns} idle={runtimes.idle} {library} {cell} busy={!!view.job}
            query={typed} found={search.result?.query ?? ""} {hits} {namesOf} {namesKnown}
            ontoggle={toggle} ondetails={details} onall={selectAll} onnone={selectNone}
          />
        {/if}
      </div>
      {#if open}
        <Inspector {client} {view} {session} component={open} {runtimes} {cell} {changes} names={namesOf(open)} {namesKnown}
          place={place?.id === open.id ? place : null} docked={!!side} ontoggle={toggle} onown={() => (place = null)} onclose={closeDetails} />
      {/if}
    </div>
  </div>
{/if}

{#if step.kind === "choose"}
  <!-- the choice is made in the list, so there is no button for it here -->
  <Dock {client} {view}><p class="say">Nothing is selected yet. Tick the runtimes that a component should go to.</p></Dock>
{:else}
  <Dock {client} {view} />
{/if}

{#if asking}
  <PresetToggle {client} {view} {session} {...asking} onclose={() => (asking = null)} />
{/if}

<style>
  .work.split {
    display: grid;
    gap: 20px;
    align-items: start;
  }
  .list {
    min-width: 0;
  }
  .empty {
    display: grid;
    gap: 10px;
    justify-items: start;
    max-width: 80ch;
  }
</style>
