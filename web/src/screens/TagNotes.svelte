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
  <p class="warn notes" role="status">Tags are not shown, because <span class="mono">tags.yml</span> cannot be read: <span class="t">{tags.problem}</span>. Install is not affected.</p>
{:else if tags.stale.length}
  <details class="notes">
    <summary>{plural(tags.stale.length, "tagged component is", "tagged components are")} gone or renamed</summary>
    <p class="muted">Tag a renamed component again under its new name, then remove the old entry.</p>
    <ul>
      {#each tags.stale as s (s.id.ref)}
        <li>
          <span class="t">{s.id.label}: {s.tags.join(", ")}</span>
          <button class="small" aria-label={`Remove the tags of ${s.id.label}`} disabled={!!view.job} onclick={() => act("Remove tags", () => client.setTags(s.id, [], s.tags))}>Remove</button>
        </li>
      {/each}
    </ul>
  </details>
{/if}

<style>
  .notes { margin: 0 0 12px; font-size: var(--fs-small); overflow-wrap: anywhere; }
  .t { white-space: pre-wrap; }
  ul { list-style: none; margin: 8px 0 0; padding: 0; display: grid; gap: 6px; }
  li { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
</style>
