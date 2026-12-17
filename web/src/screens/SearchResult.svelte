<script lang="ts">
  import type { Component, SearchHit, SearchMatch } from "../api/types";
  import type { SameNames } from "../lib/library";
  import Marked from "../lib/Marked.svelte";
  import { plural } from "../lib/session";
  import NameNotes from "./NameNotes.svelte";

  // What a search adds to a component's row: where the component comes
  // from, which names it shares, and the places that match.
  let { component, names, namesKnown, hit, query, onopen }: {
    component: Component;
    names: SameNames;
    namesKnown: boolean;
    /** Undefined while the files are searched, or when only the name matches. */
    hit: SearchHit | undefined;
    /** The text the hit answers, escaped as its excerpts are. */
    query: string;
    onopen: (m: SearchMatch) => void;
  } = $props();

  const few = 3;
  let all = $state(false);
  // a name match needs no line of its own: the row shows both names
  const places = $derived(hit?.matches.filter((m) => m.path) ?? []);
  const shown = $derived(all ? places : places.slice(0, few));
</script>

<div class="result">
  <p class="source muted">
    {#if component.vendored}
      Vendored from <span class="t">{component.source || component.origin}</span>,
      {#if component.pins.length}pinned at {#each component.pins as pin, i (pin)}{i ? ", " : ""}<span class="mono t" title={pin}>{pin.slice(0, 12)}</span>{/each}{:else}<span class="warning">not pinned</span>{/if}
    {:else}
      Own component
    {/if}
  </p>
  <NameNotes {component} {names} {namesKnown} />
  {#if shown.length}
    <ul aria-label={`Matches in ${component.installed.label}`}>
      {#each shown as m, i (i)}
        <li>
          <button class="match" title="Open the file at this line" onclick={() => onopen(m)}>
            <span class="place mono">{m.file}:{m.line}{m.field === "description" ? " · description" : ""}</span>
            <span class="excerpt"><Marked text={m.excerpt} {query} /></span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
  {#if places.length > few}
    <button class="text small" aria-expanded={all} onclick={() => (all = !all)}>
      {all ? "Show fewer matches" : `Show ${plural(places.length - few, "more match", "more matches")}`}
    </button>
  {/if}
  {#if hit?.more}<p class="muted">This component has more matches than are listed here.</p>{/if}
</div>

<style>
  .result {
    grid-column: 1 / -1;
    display: grid;
    gap: 6px;
    min-width: 0;
    justify-items: start;
  }
  p {
    font-size: var(--fs-small);
  }
  .source {
    overflow-wrap: anywhere;
  }
  .source .t {
    white-space: pre-wrap;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    width: 100%;
    display: grid;
    gap: 2px;
  }
  .match {
    width: 100%;
    height: auto;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-content: stretch;
    justify-items: start;
    gap: 1px;
    padding: 5px 9px;
    border-color: transparent;
    background: var(--raised);
    box-shadow: none;
    font-weight: 400;
    text-align: left;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .place {
    color: var(--muted);
    font-size: 12px;
  }
  .excerpt {
    color: var(--text);
  }
</style>
