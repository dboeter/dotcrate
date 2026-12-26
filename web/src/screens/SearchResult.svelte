<script lang="ts">
  import type { Component, SearchHit, SearchMatch } from "../api/types";
  import type { SameNames } from "../lib/library";
  import Marked from "../lib/Marked.svelte";
  import { plural } from "../lib/session";
  import NameNotes from "./NameNotes.svelte";

  // What a search adds under a component: where it comes from, which
  // names it shares, and the places that match.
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
  const pins = $derived(component.pins.map((p) => p.slice(0, 12)).join(", "));
</script>

<div class="result">
  <p class="steel small t" title={component.pins.join(", ")}>{component.vendored ? `Borrowed from ${component.source || component.origin}, ${pins ? `pinned at ${pins}` : "not pinned"}` : "Your own component"}</p>
  <NameNotes {component} {names} {namesKnown} />
  {#if shown.length}
    <ul aria-label={`Matches in ${component.installed.label}`}>
      {#each shown as m, i (i)}
        <li data-row>
          <button class="match" data-cell data-col="name" tabindex="-1" title="Open the file at this line" onclick={() => onopen(m)}>
            <span class="where mono">{m.file}:{m.line}</span>
            <span class="t"><Marked text={m.excerpt} {query} /></span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
  {#if places.length > few}
    <button class="plain small" aria-expanded={all} onclick={() => (all = !all)}>
      {all ? "Show fewer matches" : `Show ${plural(places.length - few, "more match", "more matches")}`}
    </button>
  {/if}
  {#if hit?.more}<p class="steel small">This component has more matches than are listed here.</p>{/if}
</div>

<style>
  .result {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 5px;
    justify-items: start;
  }
  ul {
    width: 100%;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 2px;
    list-style: none;
  }
  .match {
    width: 100%;
    min-height: 0;
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-start;
    gap: 0 14px;
    padding: 4px 9px;
    border: none;
    background: var(--inset);
    font-weight: 400;
    text-align: left;
  }
  .where {
    line-height: 21px;
    color: var(--steel);
    overflow-wrap: anywhere;
  }
</style>
