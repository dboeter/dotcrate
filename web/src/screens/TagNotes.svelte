<script lang="ts">
  import type { Client } from "../api/client";
  import type { Tags } from "../api/types";
  import { act } from "../lib/notice.svelte";
  import { plural } from "../lib/session";
  import type { View } from "../lib/view";

  // What is wrong with tags.yml. Neither case blocks anything.
  let { client, view, tags }: { client: Client; view: View; tags: Tags } = $props();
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
          <button class="compact" aria-label={`Remove the tags of ${s.id.label}`} disabled={!!view.job} onclick={() => act("Remove tags", () => client.setTags(s.id, [], s.tags))}>Remove</button>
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
