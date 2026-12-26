<script lang="ts">
  import type { Client } from "../api/client";
  import type { DiffResponse, HistoryResponse, Source, State } from "../api/types";
  import Diff from "../lib/Diff.svelte";
  import Dock from "../lib/Dock.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import { act } from "../lib/notice.svelte";
  import { href } from "../lib/route";
  import { checkUpdates } from "../lib/updates";
  import type { View } from "../lib/view";
  import HistoryPanel from "./HistoryPanel.svelte";
  import SourceBlock from "./SourceBlock.svelte";

  let { client, view, session }: { client: Client; view: View; session: State } = $props();

  const busy = $derived(!!view.job || view.startingJob);

  let last = $state.raw<{ name: string; d: DiffResponse } | null>(null);
  async function showLast(src: Source) {
    const d = await act("Read the last change", () => client.upstreamDiff(src.name));
    if (d && client.isShown(d.revision)) last = { name: src.name.label, d };
  }

  let history = $state.raw<HistoryResponse | null>(null);
  async function showHistory(src: Source) {
    const h = await act("Read the source history", () => client.history(src.name));
    if (h && client.isShown(h.revision)) history = h;
  }
</script>

<div class="page reading">
  <div class="head">
    <h1>Sources</h1>
    <p class="steel">Repositories you borrow from. Each stays at its pin until you move it.</p>
    <div class="row acts">
      {#if session.sources.length}
        <button disabled={busy || !!session.dirty.length} onclick={() => checkUpdates(client)}>Check for updates</button>
      {/if}
      <a class="button" href={href("add")}>Add a repository</a>
    </div>
  </div>

  {#each session.sources as source (source.name.ref)}
    <SourceBlock {client} {view} {session} {source} onlast={() => showLast(source)} onhistory={() => showHistory(source)} />
  {:else}
    <div class="board empty">
      <p>You borrow nothing yet. <a href={href("add")}>Add a repository</a> to pick skills, agent definitions or hooks from it.</p>
    </div>
  {/each}
</div>

<Dock {client} {view} />

{#if last && last.d.revision === view.shown}
  <Drawer title="Last change" path={last.name} onclose={() => (last = null)}>
    <Diff files={last.d.files} from={last.d.old} to={last.d.new} empty="DotCrate has no earlier copy of this source, or nothing changed." />
  </Drawer>
{/if}
{#if history && history.revision === view.shown}
  <HistoryPanel {client} {view} {session} {history} onclose={() => (history = null)} />
{/if}

<style>
  .acts {
    margin-left: auto;
  }
  @media (max-width: 720px) {
    .acts {
      margin-left: 0;
    }
  }
</style>
