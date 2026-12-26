<script lang="ts">
  import { untrack } from "svelte";
  import type { Client } from "../api/client";
  import type { Component } from "../api/types";
  import { act } from "../lib/notice.svelte";
  import { parseTags } from "../lib/tags";
  import { regainFocus } from "../lib/trap";
  import type { View } from "../lib/view";

  // The tags of the open component: free text, and the tags other
  // components have, so that one subject keeps one word.
  let { client, view, component, known }: { client: Client; view: View; component: Component; known: [string, number][] } = $props();

  // `shown` is what the field started from. When the stored tags change under
  // it (another tab, an edit of the file), the field takes them, so that a
  // second click cannot drop that change; `lost` keeps what was typed.
  let shown = $state.raw(untrack(() => component.tags));
  let text = $state(untrack(() => component.tags.join(", ")));
  let lost = $state("");
  let field = $state<HTMLInputElement | null>(null);
  $effect.pre(() => {
    const stored = component.tags;
    untrack(() => {
      if (stored.join() === shown.join()) return;
      const mine = parseTags(text);
      if (mine.join() !== shown.join() && mine.join() !== stored.join()) lost = mine.join(", ");
      shown = stored;
      text = stored.join(", ");
    });
  });
  const typed = $derived(parseTags(text));
  const changed = $derived(typed.join() !== component.tags.join());

  function flip(tag: string) {
    text = (typed.includes(tag) ? typed.filter((t) => t !== tag) : [...typed, tag].sort()).join(", ");
  }

  async function save() {
    lost = "";
    if (await act("Save tags", () => client.setTags(component.tagId, typed, shown))) lost = "";
    regainFocus(field);
  }
</script>

<section>
  <h3>Tags</h3>
  <form class="row" onsubmit={(e) => { e.preventDefault(); void save(); }}>
    <input type="text" aria-label="Tags" placeholder="writing, planning" bind:this={field} bind:value={text} />
    <button type="submit" disabled={!!view.job || !changed}>Save tags</button>
  </form>
  {#if lost}
    <p class="callout small t" role="status">These tags changed elsewhere. The field shows the stored tags. You typed: {lost}</p>
  {/if}
  {#if known.length}
    <div class="known" role="group" aria-label="Tags in use">
      {#each known as [tag] (tag)}
        <button class="compact" aria-pressed={typed.includes(tag)} onclick={() => flip(tag)}><span class="t">{tag}</span></button>
      {/each}
    </div>
  {/if}
  <p class="steel small">Your own words for finding it, separated by commas. A tag selects nothing.</p>
</section>

<style>
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
  }
  form {
    flex-wrap: nowrap;
  }
  input {
    flex: 1;
    min-width: 0;
  }
  .known {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .known [aria-pressed="true"] {
    border-color: var(--ink);
    background: var(--ink);
    color: var(--board);
  }
</style>
