<script lang="ts" module>
  import type { Update, UpdateComponent } from "../api/types";

  /** A component an update would add: not in the config yet. */
  export interface Offer {
    update: Update;
    component: UpdateComponent;
  }
</script>

<script lang="ts">
  import type { Component, ComponentType, Runtime, SearchHit, SearchMatch, State } from "../api/types";
  import { cellText, ruleOf, type Cell } from "../lib/grid";
  import type { SameNames } from "../lib/library";
  import type { LibraryView } from "../lib/libraryview.svelte";
  import Marked from "../lib/Marked.svelte";
  import Menu, { type MenuItem } from "../lib/Menu.svelte";
  import { href } from "../lib/route";
  import { rover } from "../lib/rover";
  import { capital, needsReview, plural, typeName } from "../lib/session";
  import { layoutOf } from "../lib/shape";
  import SearchResult from "./SearchResult.svelte";

  // Every component with a slot per runtime. The table is one Tab stop:
  // the arrow keys move in it (rover.ts).
  let { session, room, rows, offers, types, columns, idle, library, cell, busy, query, found, hits, namesOf, namesKnown, ontoggle, ondetails, onall, onnone }: {
    session: State;
    /** The width there is for the grid. It is given and not measured, so opening the details takes one step and not two. */
    room: number;
    rows: Component[];
    offers: Offer[];
    types: ComponentType[];
    /** The runtimes with a column, and those left out because nothing uses them. */
    columns: Runtime[];
    idle: Runtime[];
    library: LibraryView;
    cell: (c: Component, runtime: string) => Cell;
    busy: boolean;
    /** The search text as typed, and the text the hits answer. */
    query: string;
    found: string;
    hits: ReadonlyMap<string, SearchHit>;
    namesOf: (c: Component) => SameNames;
    namesKnown: boolean;
    ontoggle: (rt: Runtime, c: Component, box: HTMLInputElement) => void;
    ondetails: (c: Component, match?: SearchMatch) => void;
    onall: (rt: Runtime, type: ComponentType) => void;
    onnone: (rt: Runtime, type: ComponentType) => void;
  } = $props();

  const boards = $derived(types.map((type) => ({ type, rows: rows.filter((c) => c.type === type) })).filter((b) => b.rows.length));
  const total = (type: ComponentType) => session.components.filter((c) => c.type === type).length;
  const span = $derived(columns.length + 4);

  const layout = $derived(layoutOf(room, columns.length));

  function actions(rt: Runtime, type: ComponentType): (MenuItem | null)[] {
    const list = rt.lists[type];
    const many = typeName(type, 2);
    const only: MenuItem = {
      label: `Show only the ${many} on ${rt.name}`,
      run: () => {
        library.type = type;
        library.runtime = rt.name;
      },
    };
    if (list?.preset) return [{ label: `Change the preset in Runtimes`, run: () => (location.hash = href("runtimes")) }, null, only];
    return [
      { label: `Select all ${many}`, disabled: busy || (list?.mode === "all" && !list.exclude.length), run: () => onall(rt, type) },
      { label: "Select none", disabled: busy || ruleOf(list) === "none", run: () => onnone(rt, type) },
      null,
      only,
    ];
  }

  const offered = (c: UpdateComponent) => (c.approval === "reviewed" || c.approval === "approved" ? "Reviewed" : "Review update");
</script>

{#snippet act(c: Component)}
  {#if needsReview(c)}
    <a class="button compact" data-cell data-col="act" tabindex="-1" href={href("review", c.id)}>{c.refused ? "See refusal" : "Review"}</a>
  {:else if c.update}
    {@const source = session.updates.find((u) => u.components.some((x) => x.id === c.id))?.source}
    {#if source}
      <a class="button compact" data-cell data-col="act" tabindex="-1" href={href("update", source.ref, c.id)}>{c.update === "reviewed" ? "Reviewed" : "Review update"}</a>
    {/if}
  {/if}
{/snippet}

{#snippet more()}
  <button class="plain" aria-expanded={library.idle} title={`${idle.map((r) => r.name).join(" and ")}: not on this machine, and nothing selects them`} onclick={() => (library.idle = !library.idle)}>
    {library.idle ? "Fewer runtimes" : `${plural(idle.length, "more runtime")}`}
  </button>
{/snippet}

<p class="visually-hidden" id="grid-help">The arrow keys move between components and runtimes. The Space key selects a component for a runtime, or clears it.</p>
{#if layout.shape === "cards" && idle.length}<p class="more">{@render more()}</p>{/if}
<table class={layout.shape} class:close={layout.close} use:rover aria-label="Components by runtime" aria-describedby="grid-help">
  <thead>
    <tr>
      <th scope="col" class="name">Component</th>
      <th scope="col" class="desc"><span class="visually-hidden">What it is for</span></th>
      <th scope="col" class="origin">Origin</th>
      {#each columns as rt (rt.name)}
        <th scope="col" class="rt" title={rt.installed ? undefined : `There is no ${rt.name} folder in your home directory. Install still writes the files it would read.`}>
          <span class="stencil">{rt.name}</span>
          {#if !rt.installed}<span class="absent">not found here</span>{/if}
        </th>
      {/each}
      <th class="act">{#if layout.shape !== "cards" && idle.length}{@render more()}{/if}</th>
    </tr>
  </thead>

  {#if offers.length}
    <tbody>
      <tr class="board-head"><th scope="rowgroup" class="name"><h2>Offered by an update <span class="num">{offers.length}</span></h2></th><td colspan={span - 1}></td></tr>
      {#each offers as { update, component: c } (c.id)}
        <tr data-row data-offer={c.id}>
          <th scope="row" class="name"><span class="t">{c.name}</span></th>
          <td class="desc"><span class="line">New {typeName(c.type)}, not in your config yet</span></td>
          <td class="origin"><span class="line" title={update.source.label}>{update.source.label}</span></td>
          {#each columns as rt (rt.name)}
            <td class="rt">{#if c.destinations.includes(rt.name)}<span class="crate add" title={`${rt.name} takes it when you update the source`}></span><span class="on">{rt.name}</span>{/if}</td>
          {/each}
          <td class="act"><a class="button compact" data-cell data-col="act" tabindex="-1" href={href("update", update.source.ref, c.id)}>{offered(c)}</a></td>
        </tr>
      {/each}
    </tbody>
  {/if}

  {#each boards as board (board.type)}
    <tbody>
      <tr class="board-head" data-row>
        <th scope="rowgroup" class="name">
          <h2>{capital(typeName(board.type, 2))} <span class="num">{board.rows.length === total(board.type) ? board.rows.length : `${board.rows.length} of ${total(board.type)}`}</span></h2>
        </th>
        <td class="desc"></td>
        <td class="origin"></td>
        {#each columns as rt (rt.name)}
          <td class="rt">
            {#if rt.types.includes(board.type)}
              {@const rule = ruleOf(rt.lists[board.type])}
              <Menu label={`${capital(typeName(board.type, 2))} on ${rt.name}: ${rule}`} items={actions(rt, board.type)} class="rule" data-cell data-col={rt.name} tabindex={-1}>
                <span class="on">{rt.name}</span>{rule}
              </Menu>
            {:else}
              <span class="never" title={`${rt.name} takes no ${typeName(board.type, 2)}`}>takes none</span>
            {/if}
          </td>
        {/each}
        <td class="act"></td>
      </tr>
      {#each board.rows as c (c.id)}
        <tr data-row data-id={c.id} class:open={c.id === library.open}>
          <th scope="row" class="name">
            <button class="plain name" data-cell data-col="name" data-name={c.id} tabindex="-1" aria-expanded={c.id === library.open} onclick={() => ondetails(c)}>
              <span class="t"><Marked text={c.installed.label} {query} /></span>
            </button>
            {#if c.installed.label !== c.name}<span class="was">ships as <span class="t"><Marked text={c.name} {query} /></span></span>{/if}
          </th>
          <td class="desc">
            <span class="line" title={c.description}>{#each c.tags as t (t)}<span class="tag">{t}</span>{/each}{c.description || "No description"}</span>
          </td>
          <td class="origin"><span class="line" title={c.origin}>{c.origin}</span></td>
          {#each columns as rt (rt.name)}
            {@const state = cell(c, rt.name)}
            <td class="rt">
              {#if state === "unsupported"}
                <span class="never" aria-hidden="true">–</span>
              {:else}
                <label class="slot">
                  <input
                    type="checkbox"
                    class="crate {state}"
                    data-cell
                    data-col={rt.name}
                    tabindex="-1"
                    aria-label={`${c.installed.label} on ${rt.name}`}
                    title={cellText[state]}
                    aria-disabled={busy}
                    checked={c.runtimes[rt.name] === "included"}
                    onclick={(e) => busy && e.preventDefault()}
                    onchange={(e) => ontoggle(rt, c, e.currentTarget)}
                  />
                  <span class="on">{rt.name}</span>
                </label>
              {/if}
            </td>
          {/each}
          <td class="act">{@render act(c)}</td>
        </tr>
        {#if query}
          <tr class="found" data-found={c.id}>
            <td colspan={span}>
              <SearchResult component={c} names={namesOf(c)} {namesKnown} hit={hits.get(c.id)} query={found} onopen={(m) => ondetails(c, m)} />
            </td>
          </tr>
        {/if}
      {/each}
    </tbody>
  {/each}
</table>

<style>
  /* the widths of the columns are in shape.ts too */
  table {
    width: 100%;
    border-collapse: separate;
    border-spacing: 0;
    table-layout: fixed;
  }
  th,
  td {
    padding: 0;
    text-align: left;
    font-weight: 400;
  }
  th.name {
    width: 236px;
  }
  th.origin {
    width: 164px;
  }
  .rt {
    width: 88px;
    text-align: center;
  }
  .close .rt {
    width: 80px;
  }
  .act {
    width: 128px;
    text-align: right;
  }

  /* the names on the crates stay in sight while the list scrolls */
  thead th {
    position: sticky;
    top: var(--rail-h);
    z-index: 3;
    height: 38px;
    vertical-align: bottom;
    padding: 6px 0 7px;
    background: var(--floor);
    color: var(--steel);
    font-size: var(--small);
    line-height: 18px;
  }
  thead .name {
    padding-left: 16px;
  }
  thead .stencil {
    display: block;
    color: var(--ink);
  }
  .absent {
    display: block;
    line-height: 14px;
    font-size: 12px;
  }

  tbody::after {
    content: "";
    display: block;
    height: 18px;
  }
  tbody td,
  tbody th {
    background: var(--board);
    border-bottom: 1px solid var(--seam);
    height: 37px;
  }
  tbody tr:last-child > * {
    border-bottom-color: transparent;
  }
  .board-head > * {
    height: 44px;
  }
  .board-head th {
    border-top-left-radius: var(--round);
  }
  .board-head > :last-child {
    border-top-right-radius: var(--round);
  }
  .num {
    font-weight: 400;
    color: var(--steel);
  }
  .board-head :global(.rule) {
    min-height: 26px;
    max-width: 100%;
    padding: 1px 4px;
    border-color: transparent;
    background: none;
    color: var(--link);
    font-size: var(--small);
    line-height: 17px;
    text-decoration: underline;
    text-decoration-thickness: 1px;
    text-underline-offset: 3px;
  }
  .board-head :global(.rule:hover:not(:disabled)) {
    background: var(--inset);
  }

  tbody .name {
    padding: 6px 14px 6px 16px;
  }
  .board-head h2 {
    white-space: nowrap;
  }
  button.name {
    padding: 0;
    color: var(--ink);
    font-weight: 500;
    text-decoration-color: transparent;
  }
  button.name:hover {
    text-decoration-color: currentColor;
  }
  .was {
    display: block;
    font-size: var(--small);
    line-height: 17px;
    color: var(--steel);
  }
  .desc {
    padding-right: 20px;
    color: var(--steel);
  }
  .line {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tag {
    margin-right: 6px;
    padding: 1px 6px;
    border: 1px solid var(--edge);
    border-radius: 2px;
    font-size: 12.5px;
    overflow-wrap: anywhere;
    color: var(--ink);
  }
  td.origin {
    padding-right: 10px;
    color: var(--steel);
  }
  .slot {
    display: grid;
    place-items: center;
    min-height: 36px;
    cursor: pointer;
  }
  .slot .crate {
    cursor: inherit;
  }
  .slot:hover .crate {
    outline: 2px solid var(--press);
    outline-offset: 2px;
  }
  .slot .crate:focus-visible {
    outline: 2px solid var(--link);
    outline-offset: 2px;
  }
  .on {
    display: none;
  }
  .never {
    font-size: var(--small);
    color: var(--steel);
    opacity: 0.8;
  }
  td.act {
    padding-right: 12px;
  }
  .act .button {
    min-height: 26px;
    padding: 1px 10px;
    font-size: var(--small);
  }
  tbody tr:not(.found, .board-head):hover > * {
    background: var(--inset);
  }
  tr.open > * {
    background: var(--inset);
  }
  tr.open > :first-child {
    box-shadow: inset 3px 0 0 var(--ink);
  }
  tbody tr:has(+ .found) > * {
    border-bottom-color: transparent;
  }
  .found td {
    height: auto;
    padding: 0 16px 12px;
  }

  /* a column without room keeps its place in the table and takes no width */
  .described .origin,
  .names :is(.origin, .desc) {
    width: 0;
    padding: 0;
    overflow: hidden;
    visibility: hidden;
  }
  .names .name {
    width: auto;
  }

  .more {
    margin-bottom: 8px;
    text-align: right;
    font-size: var(--small);
  }

  /* a card per component, with one line of slots */
  table.cards,
  .cards tbody {
    display: block;
  }
  .cards thead {
    display: none;
  }
  .cards tbody {
    margin-bottom: 14px;
    border-radius: var(--round);
    background: var(--board);
  }
  .cards tbody::after {
    display: none;
  }
  .cards tr {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px 16px;
    padding: 11px 14px;
    border-bottom: 1px solid var(--seam);
  }
  .cards tbody :is(th, td),
  .cards tbody td:is(.act, .origin) {
    width: auto;
    height: auto;
    padding: 0;
    border: none;
    background: none !important;
    box-shadow: none !important;
  }
  .cards th.name {
    flex: 1 1 50%;
  }
  .cards .board-head th.name {
    flex-basis: 100%;
  }
  .cards td.origin {
    font-size: var(--small);
  }
  .cards td.desc {
    order: 1;
    flex-basis: 100%;
    font-size: var(--small);
  }
  .cards .desc .line {
    white-space: normal;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    line-clamp: 2;
    -webkit-line-clamp: 2;
  }
  .cards td.rt {
    order: 2;
    font-size: var(--small);
  }
  .cards td.act {
    order: 3;
    margin-left: auto;
  }
  .cards tbody td:empty,
  .cards td.rt:has(.never) {
    display: none;
  }
  .cards .slot {
    display: flex;
    align-items: center;
    gap: 7px;
  }
  .cards .on {
    display: inline;
  }
  .cards .board-head :global(.rule) {
    gap: 5px;
    padding: 1px 0;
  }
  .cards .found {
    padding-top: 0;
  }
  .cards .found td {
    flex-basis: 100%;
  }
  .cards tbody tr:has(+ .found) {
    border-bottom-color: transparent;
  }
</style>
