<script lang="ts">
  import type { Client } from "../api/client";
  import type { Tags } from "../api/types";
  import { act } from "../lib/notice.svelte";
  import { Rest } from "../lib/rest.svelte";
  import { plural } from "../lib/session";
  import { regainFocus } from "../lib/trap";
  import type { View } from "../lib/view";

  // What is wrong with tags.yml. Neither case blocks anything.
  let { client, view, tags }: { client: Client; view: View; tags: Tags } = $props();

  // the next entry moves up to the place of the one that was removed
  const rest = new Rest();
  async function drop(entry: Tags["stale"][number]) {
    await act("Remove tags", () => client.setTags(entry.id, [], entry.tags));
    regainFocus();
  }
</script>

{#if tags.problem}
  <p class="callout small notes t" role="status">Tags are not shown, because tags.yml cannot be read: {tags.problem}. Install is not affected.</p>
{:else if tags.stale.length}
  <details class="notes small">
    <summary>{plural(tags.stale.length, "tagged component is", "tagged components are")} gone or renamed</summary>
    <p class="steel">Tag a renamed component again under its new name, then remove the old entry.</p>
    <ul>
      {#each tags.stale as s (s.id.ref)}
        <li>
          <span class="t">{s.id.label}: {s.tags.join(", ")}</span>
          <button class="compact" aria-label={`Remove the tags of ${s.id.label}`} disabled={!!view.job} aria-disabled={rest.on} onclick={() => rest.once(() => drop(s))}>Remove</button>
        </li>
      {/each}
    </ul>
  </details>
{/if}

<style>
  .notes {
    margin: 0 0 12px;
  }
  summary {
    cursor: pointer;
  }
  ul {
    margin: 8px 0 0;
    padding: 0;
    display: grid;
    gap: 6px;
    list-style: none;
  }
  li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
  }
</style>
