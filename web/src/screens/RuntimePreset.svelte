<script lang="ts">
  import type { Client } from "../api/client";
  import type { Runtime, State } from "../api/types";
  import { act } from "../lib/notice.svelte";
  import { presetEffect, presetOf, reason } from "../lib/presets";
  import type { View } from "../lib/view";

  // Where a runtime's skills come from, and a change of that: it shows
  // which skills come and go before it saves anything.
  let { client, view, session, runtime }: { client: Client; view: View; session: State; runtime: Runtime } = $props();

  const current = $derived(runtime.lists.skills?.preset ?? "");
  let picked = $state<string | null>(null);
  const target = $derived(picked === null || picked === current ? null : picked);
  const preset = $derived(target ? presetOf(session, target) : undefined);
  const effect = $derived(preset ? presetEffect(session, runtime.name, preset) : null);

  async function apply() {
    const name = target;
    if (name === null) return;
    const what = name ? `Use preset ${name} on ${runtime.name}` : `Give ${runtime.name} its own list`;
    if (await act(what, () => client.usePreset(runtime.name, name))) picked = null;
  }
</script>

<p>Skills: {reason(session, runtime, "skills")}</p>
{#if session.presets.length}
  <label class="row">Use
    <select aria-label={`Skills of ${runtime.name}`} value={target ?? current} disabled={!!view.job} onchange={(e) => (picked = e.currentTarget.value)}>
      <option value="">Own list</option>
      {#each session.presets as p (p.name)}<option value={p.name}>Preset {p.name}</option>{/each}
    </select>
  </label>
{/if}
{#if target !== null}
  <div class="change" role="group" aria-label={`Change the skills of ${runtime.name}`}>
    {#if preset?.problem}
      <p class="error t">{preset.problem}</p>
    {:else if effect}
      <p>Adds: <span class="t">{effect.added.join(", ") || "nothing"}</span></p>
      <p>Removes: <span class="t">{effect.removed.join(", ") || "nothing"}</span></p>
      {#if !current}<p>The own list of {runtime.name} is replaced.</p>{/if}
    {:else}
      <p>{runtime.name} gets a copy of preset {current}. Its skills stay the same, and later changes of the preset no longer reach it.</p>
    {/if}
    <div class="row">
      <button disabled={!!view.job || !!preset?.problem} onclick={apply}>{target ? `Use preset ${target}` : "Use own list"}</button>
      <button class="text" onclick={() => (picked = null)}>Cancel</button>
    </div>
  </div>
{/if}

<style>
  label { margin-bottom: 12px; }
  .row { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
  p { margin: 8px 0; overflow: auto; }
  .change { margin: 12px 0; padding-left: 12px; border-left: 2px solid var(--rule); }
</style>
