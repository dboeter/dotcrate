<script lang="ts">
  import type { Client } from "../api/client";
  import type { DiffResponse, Ref, State } from "../api/types";
  import Diff from "../lib/Diff.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import { act } from "../lib/notice.svelte";
  import { reason } from "../lib/presets";
  import { isKept, isRemoved, plural, shortPaths, staleLabel } from "../lib/session";
  import Path from "../lib/Path.svelte";

  let { client, session, onclose, install }: {
    client: Client; session: State; onclose: () => void; install: (digest: string) => void;
  } = $props();
  const owners = $derived([...new Set([...session.records, ...session.status].map(r => r.owner))]);
  const prefixes = $derived(shortPaths(session));
  const upToDate = $derived(session.status.length > 0 && session.status.every(v => v.code === "OK"));
  const removals = $derived(session.status.filter(isRemoved).length);
  const kept = $derived(session.status.filter(isKept).length);
  let diff = $state.raw<DiffResponse | null>(null);

  async function inspect(dest: Ref) {
    const result = await act("Inspect file", () => client.diff(dest));
    if (result && client.isShown(result.revision)) diff = result;
  }
</script>

<Drawer title="Preview install" {onclose}>
  {#if upToDate}
    <p><span class="pill positive">Up to date</span> Installed files already match this plan.</p>
  {:else}
    <p>All selected destinations are included, even when the component list is filtered.{#if removals} <strong>{plural(removals, "removal")}</strong> from all runtimes, listed below.{/if}</p>
    {#if kept}<p><strong>{plural(kept, "deselected entry stays", "deselected entries stay")}</strong> in place and DotCrate stops managing {kept === 1 ? "it" : "them"}. A runtime can still load what stays.</p>{/if}
  {/if}
  {#each owners as owner (owner)}
    {@const runtime = session.runtimes.find(r => r.name === owner)}
    <section>
      <h3 class="t">{owner || "No longer selected"}</h3>
      {#if runtime?.lists.skills?.preset}<p class="muted">Skills: {reason(session, runtime, "skills")}</p>{/if}
      {#each session.records.filter(r => r.owner === owner) as record, i (i)}
        {@const verdicts = session.status.filter(v => v.owner === owner && v.destination.ref === record.destination.ref)}
        <div class="entry">
          <button class="text" onclick={() => inspect(record.destination)}><Path label={record.destination.label} {prefixes} /></button>
          <span>{record.kind}{#if record.renderer || record.component} · <span class="t">{record.renderer || record.component}</span>{/if}</span>
          {#each verdicts as v, j (j)}<span class:warning={v.code !== "OK"}>{#if v.key}<span class="t">{v.key}</span> {/if}{v.code}</span>{/each}
        </div>
      {/each}
      {#each session.status.filter(v => v.owner === owner && !session.records.some(r => r.owner === owner && r.destination.ref === v.destination.ref)) as v, j (j)}
        <div class="entry">
          <button class="text" onclick={() => inspect(v.destination)}><Path label={v.destination.label} {prefixes} /></button>
          <span>{#if v.key}<span class="t">{v.key}</span> · {/if}{staleLabel(v)}</span>
        </div>
      {/each}
    </section>
  {/each}
  <div class="actions">
    <a href="#components" onclick={onclose}>Edit selection</a>
    <button class="primary" disabled={!session.planDigest} onclick={() => install(session.planDigest)}>Install</button>
  </div>
</Drawer>
{#if diff}
  <Drawer title="File changes" onclose={() => diff = null}>
    <Diff files={diff.files} from={diff.old} to={diff.new} />
  </Drawer>
{/if}

<style>
  section { margin: 20px 0; }
  .entry { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 8px 0; border-bottom: 1px solid var(--rule); overflow: auto; }
  .actions { display: flex; justify-content: space-between; align-items: center; }
</style>
