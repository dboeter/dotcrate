<script lang="ts">
  import type { Client } from "../api/client";
  import type { HistoryEntry, HistoryResponse, Revision, State } from "../api/types";
  import Drawer from "../lib/Drawer.svelte";
  import { openWhen } from "../lib/fold";
  import { entryTitle, samePins, shortPins, when } from "../lib/history";
  import { href } from "../lib/route";
  import { plural } from "../lib/session";
  import { stageRevision } from "../lib/updates";
  import type { View } from "../lib/view";

  // What happened to one source on this machine, and the way back to a
  // revision it had. It explains; it approves nothing.
  let { client, view, session, history, onclose }: {
    client: Client; view: View; session: State; history: HistoryResponse; onclose: () => void;
  } = $props();

  const earlier = $derived(history.revisions.filter((r) => !r.current));
  const used = (r: Revision) => {
    const text = [r.since && `from ${when(r.since)}`, r.until && `until ${when(r.until)}`].filter(Boolean).join(" ");
    return text ? `In use ${text}` : "The time was not recorded";
  };
  const moves = (e: HistoryEntry) => {
    if (e.kind === "postpone") return `Stayed at ${shortPins(e.from)}. The update went to ${shortPins(e.proposed)}.`;
    return samePins(e.from, e.to) ? `The pin stayed at ${shortPins(e.to)}.` : `From ${shortPins(e.from)} to ${shortPins(e.to)}.`;
  };

  async function preview(r: Revision) {
    // the check replaces the state this panel shows, so it closes first
    const [api, source] = [client, history.source];
    onclose();
    if (await stageRevision(api, source, r.id)) location.hash = href("update", source.ref);
  }
</script>

<Drawer title="Source history" path={history.source.label} {onclose}>
  {#if history.problem}<p class="callout bad t">The history cannot be read: {history.problem}</p>{/if}
  {#if history.unreadable}<p class="callout">{plural(history.unreadable, "line")} of the history file cannot be read, so {history.unreadable === 1 ? "it is" : "they are"} not shown.</p>{/if}
  {#if history.untracked}
    <p class="callout">The source is not at the pin its newest entry left. Something outside this history moved it, such as a Git pull or another tool.</p>
  {/if}

  {#if earlier.length}
    <section aria-labelledby="earlier-revisions">
      <h3 id="earlier-revisions">Earlier revisions</h3>
      <p class="steel">Returning fetches the exact commit and shows what it changes before your config moves. It needs the same reviews as any update. To put one installed file back, use its backups in <a href={href("install", "files")} onclick={onclose}>Install</a>.</p>
      <ul>
        {#each earlier as r (r.id)}
          <li class="revision">
            <div>
              <p><span class="mono t">{shortPins(r.pins)}</span></p>
              <p class="steel small">{used(r)}</p>
              {#if r.note}<p class="t">{r.note}</p>{/if}
            </div>
            <button aria-label={`Preview return to ${shortPins(r.pins)}`} disabled={!!view.job || view.startingJob || !!session.dirty.length} onclick={() => preview(r)}>Preview return</button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  <section aria-labelledby="history-changes">
    <h3 id="history-changes">What happened</h3>
    {#if !history.entries.length && !history.problem}<p class="steel">Nothing is recorded yet. DotCrate records the next change of this source.</p>{/if}
    <ol>
      {#each history.entries as e (e.id)}
        <li data-testid="history-entry">
          <p class="title"><strong>{entryTitle(e)}</strong> <span class="steel small">{when(e.at)}</span></p>
          <p class="t">{moves(e)}</p>
          {#if e.gitRefFrom}<p class="t">The ref went from {e.gitRefFrom} to {e.gitRef}.</p>{/if}
          {#if e.note}<p class="t">Your reason: {e.note}</p>{/if}
          {#if e.error}<p class="bad t">{e.error}</p>{/if}
          {#if e.components.length}
            <details use:openWhen={e.components.length < 6}>
              <summary class="small">{plural(e.components.length, "component")}</summary>
              <ul>
                {#each e.components as c (c.id)}
                  <li class="small"><span class="t">{c.id}</span> <span class="steel">{c.change}{c.approved ? ", approval recorded" : ""}</span></li>
                {/each}
              </ul>
            </details>
          {/if}
        </li>
      {/each}
    </ol>
  </section>
</Drawer>

<style>
  ol,
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
  }
  .revision {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px 16px;
  }
  .revision > div {
    flex: 1 1 260px;
    min-width: 0;
  }
  .revision,
  ol > li {
    padding: 10px 0;
    border-top: 1px solid var(--seam);
  }
  ol > li {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 3px;
  }
  .title {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0 14px;
  }
  summary {
    width: max-content;
    color: var(--link);
    cursor: pointer;
  }
</style>
