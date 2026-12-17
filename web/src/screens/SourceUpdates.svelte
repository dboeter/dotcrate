<script lang="ts">
  import type { Client } from "../api/client";
  import type { Pin, Postponement, Ref, State, Update } from "../api/types";
  import { act } from "../lib/notice.svelte";
  import { samePins, shortPins, when } from "../lib/history";
  import { resumeUpdate, stageRevision } from "../lib/updates";
  import type { View } from "../lib/view";

  // What the checks found, by what the person does with it. Failed checks
  // stand apart, so a source nobody could reach never reads as up to date.
  let { client, view, session, onopen }: {
    client: Client; view: View; session: State; onopen: (update: string, component: string) => void;
  } = $props();

  const busy = $derived(!!view.job || view.startingJob);
  const available = $derived(session.updates.filter(u => u.result === "available" && !u.postponed));
  // a check that fails keeps the update staged before, postponed or not
  const failed = $derived(session.updates.filter(u => u.error));
  const unchanged = $derived(session.updates.filter(u => u.result === "unchanged"));

  interface Waiting { id: string; source: Ref; pins: Pin[]; at: string; note: string }
  const waitingOf = (source: Ref) => session.postponed.find(p => p.source.ref === source.ref);
  // a revision taken up again is listed once, as an available update
  const taken = (p: Postponement) => available.some(u => u.source.ref === p.source.ref && samePins(u.proposedPins, p.pins));
  const postponed = $derived<Waiting[]>([
    ...session.postponed.filter(p => !taken(p)),
    // put off while the source was at another pin, and found again now
    ...session.updates.filter(u => u.postponed && !waitingOf(u.source)).map(u => ({ id: "", source: u.source, pins: u.proposedPins, at: "", note: "" })),
  ]);
  const moved = (u: Update) => {
    const p = waitingOf(u.source);
    return p && !u.returning && !samePins(u.proposedPins, p.pins) ? p : null;
  };
  const runtimes = (u: Update) => [...new Set(u.components.flatMap(c => c.destinations))].sort();

  async function resume(p: Waiting) {
    const id = await resumeUpdate(client, p.source);
    if (id) onopen(id, "");
  }
  async function stageExact(p: Waiting) {
    const id = await stageRevision(client, p.source, p.id);
    if (id) onopen(id, "");
  }
  const superseded = (p: Waiting) => available.some(u => u.source.ref === p.source.ref);
</script>

{#if available.length}
  <section aria-labelledby="updates-available">
    <h2 id="updates-available">Updates available</h2>
    {#each available as item (item.source.ref)}
      {@const older = moved(item)}
      <div class="card">
        <h3 class="t line-scroll">{item.source.label} · {item.stale ? "Check again" : item.returning ? "earlier revision" : item.result}</h3>
        <p class="muted t line-scroll">Staged {when(item.checkedAt)} · {item.gitRef} · {shortPins(item.currentPins)} → {shortPins(item.proposedPins)}</p>
        <p class="muted t line-scroll">{runtimes(item).length ? `Affects ${runtimes(item).join(", ")}` : "No runtime selects a changed component."}</p>
        {#if older}
          <p>The ref now names another revision than the one you postponed ({shortPins(older.pins)}).</p>
        {/if}
        {#if item.components.length > 0}
          <ul class="update-comps">
            {#each item.components as c (c.id)}
              <li>
                <span class="t">{c.key.label}</span>
                <span class="muted">{c.type} · {c.change} · {c.approval.replaceAll("-", " ")}</span>
                {#if c.change !== "removed"}
                  <button class="text small" disabled={busy || item.stale} onclick={() => onopen(item.id, c.id)}>
                    {c.approval === "reviewed" || c.approval === "approved" ? "Reviewed" : "Review update"}
                  </button>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
        <div class="update-actions">
          <button onclick={() => onopen(item.id, "")}>{item.pinOnly ? "Review pin" : "View changes"}</button>
          <button class="text small" disabled={busy} onclick={() => act("Discard update", () => client.discardUpdate(item.id))}>Discard update</button>
        </div>
      </div>
    {/each}
  </section>
{/if}

{#if postponed.length}
  <section aria-labelledby="updates-postponed">
    <h2 id="updates-postponed">Postponed</h2>
    {#each postponed as p (p.source.ref)}
      <div class="card">
        <h3 class="t line-scroll">{p.source.label} · postponed</h3>
        <p class="muted t line-scroll">{p.at ? `Postponed ${when(p.at)} · ` : ""}revision {shortPins(p.pins)}</p>
        {#if p.note}<p class="t line-scroll">{p.note}</p>{/if}
        {#if p.id && superseded(p)}
          <p class="muted">Nothing changed in your config. Reviewing this revision replaces the staged update above.</p>
        {:else}
          <p class="muted">Nothing changed in your config. Resuming checks the source again before you review it.</p>
        {/if}
        <div class="update-actions">
          {#if p.id && superseded(p)}
            <button disabled={busy || !!session.dirty.length} onclick={() => stageExact(p)}>Review this revision</button>
          {:else}
            <button disabled={busy || !!session.dirty.length} onclick={() => resume(p)}>Resume review</button>
          {/if}
        </div>
      </div>
    {/each}
  </section>
{/if}

{#if failed.length}
  <section aria-labelledby="updates-failed">
    <h2 id="updates-failed">Failed checks</h2>
    {#each failed as item (item.source.ref)}
      <div class="card">
        <h3 class="t line-scroll">{item.source.label} · failed</h3>
        <p class="muted t line-scroll">{item.result === "failed" ? "Checked" : "The update found earlier is still staged. Found"} {when(item.checkedAt)} · {item.gitRef}</p>
        <p class="error t line-scroll">{item.error}</p>
      </div>
    {/each}
  </section>
{/if}

{#if unchanged.length}
  <section aria-labelledby="updates-unchanged">
    <h2 id="updates-unchanged">Up to date</h2>
    <div class="card">
      {#each unchanged as item (item.source.ref)}
        <p class="t line-scroll">{item.source.label} <span class="muted">· checked {when(item.checkedAt)} · {item.gitRef}</span></p>
      {/each}
    </div>
  </section>
{/if}

<style>
  section {
    display: grid;
    gap: 8px;
    margin-bottom: 18px;
  }
  h2 {
    font-size: var(--fs-small);
    font-weight: 600;
    color: var(--muted);
  }
  .card p {
    margin-block: 4px;
  }
  .update-comps {
    list-style: none;
    padding: 0;
    margin: 10px 0 12px;
    display: grid;
    gap: 6px;
  }
  .update-comps li {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }
  .update-actions {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
    margin-top: 8px;
  }
  .small {
    font-size: var(--fs-small);
  }
</style>
