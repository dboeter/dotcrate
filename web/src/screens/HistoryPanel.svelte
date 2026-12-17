<script lang="ts">
  import type { Client } from "../api/client";
  import type { HistoryResponse, Revision, State } from "../api/types";
  import Drawer from "../lib/Drawer.svelte";
  import { entryTitle, samePins, shortPins, when } from "../lib/history";
  import { plural } from "../lib/session";
  import { stageRevision } from "../lib/updates";
  import type { View } from "../lib/view";

  let { client, view, session, history, onopen, onclose }: {
    client: Client; view: View; session: State; history: HistoryResponse; onopen: (update: string) => void; onclose: () => void;
  } = $props();

  const earlier = $derived(history.revisions.filter(r => !r.current));
  const used = (r: Revision) =>
    [r.since && `from ${when(r.since)}`, r.until && `until ${when(r.until)}`].filter(Boolean).join(" ") || "time not recorded";

  async function preview(r: Revision) {
    // the check replaces the state this panel shows, so it closes first
    const [api, source, open] = [client, history.source, onopen];
    onclose();
    const id = await stageRevision(api, source, r.id);
    if (id) open(id);
  }
</script>

<Drawer title="Source history" path={history.source.label} {onclose}>
  <p>What each change of this source did on this machine. The history explains your decisions. It approves nothing.</p>
  {#if history.problem}<p class="error t line-scroll">The history cannot be read: {history.problem}</p>{/if}
  {#if history.unreadable}<p class="warning">{plural(history.unreadable, "line")} of the history file cannot be read and not shown.</p>{/if}
  {#if history.untracked}
    <p class="warning">The source is not at the pin its newest entry left. Something outside this history moved it, such as a Git pull or another tool.</p>
  {/if}
  {#if history.entries.length === 0 && !history.problem}
    <p class="empty">No changes recorded yet.</p>
  {/if}
  {#if earlier.length}
    <section aria-labelledby="earlier-revisions">
      <h3 id="earlier-revisions">Earlier revisions</h3>
      <p class="muted">
        Returning fetches the exact commit and shows its changes before your config moves. It needs the same reviews as any update.
        Restoring a backup in Files is different: it changes one installed file, leaves the source as it is, and the file then differs from the plan until the next install.
      </p>
      <ul>
        {#each earlier as r (r.id)}
          <li class="revision">
            <div class="what">
              <span class="mono t">{shortPins(r.pins)}</span> <span class="muted">{used(r)}</span>
              {#if r.note}<p class="t line-scroll">{r.note}</p>{/if}
            </div>
            <button aria-label={`Preview return to ${shortPins(r.pins)}`} disabled={!!view.job || view.startingJob || !!session.dirty.length} onclick={() => preview(r)}>Preview return</button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
  <h3>Changes</h3>
  <ol>
    {#each history.entries as e (e.id)}
      <li class="card">
        <div class="head">
          <h3>{entryTitle(e)}</h3>
          <span class="muted">{when(e.at)}</span>
        </div>
        <p class="mono t line-scroll">
          {#if e.kind === "postpone"}{shortPins(e.from)} → {shortPins(e.proposed)} (not applied)
          {:else if samePins(e.from, e.to)}{shortPins(e.to)} (pin unchanged)
          {:else}{shortPins(e.from)} → {shortPins(e.to)}{/if}
        </p>
        {#if e.gitRefFrom}<p class="mono t line-scroll">ref {e.gitRefFrom} → {e.gitRef}</p>{/if}
        {#if e.note}<p class="t line-scroll">{e.note}</p>{/if}
        {#if e.error}<p class="error t line-scroll">{e.error}</p>{/if}
        {#if e.components.length}
          <ul>
            {#each e.components as c (c.id)}
              <li class="t line-scroll">{c.id} <span class="muted">· {c.change}{c.approved ? " · approval recorded" : ""}</span></li>
            {/each}
          </ul>
        {/if}
      </li>
    {/each}
  </ol>
</Drawer>

<style>
  ol,
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 6px;
  }
  ol {
    gap: 12px;
  }
  section {
    display: grid;
    gap: 8px;
  }
  .revision {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px 12px;
    padding: 8px 0;
    border-top: 1px solid var(--rule);
  }
  .what {
    min-width: 0;
    overflow-x: auto;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 4px 12px;
  }
  .card p {
    margin-block: 6px;
  }
</style>
