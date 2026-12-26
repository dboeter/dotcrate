<script lang="ts">
  import type { Client } from "../api/client";
  import type { Component, State } from "../api/types";
  import Drawer from "../lib/Drawer.svelte";
  import { act } from "../lib/notice.svelte";
  import { listed, presetOf } from "../lib/presets";
  import type { View } from "../lib/view";

  // A runtime that uses a preset has no list of its own to edit, so a
  // checkbox there asks which of the two to change (ADR 0022).
  let { client, view, session, runtime, preset, component, on, onclose }: {
    client: Client; view: View; session: State; runtime: string; preset: string; component: Component; on: boolean; onclose: () => void;
  } = $props();

  const users = $derived(presetOf(session, preset)?.runtimes ?? []);
  const others = $derived(users.filter((r) => r !== runtime));
  const verb = $derived(on ? "Adds" : "Removes");
  const prep = $derived(on ? "to" : "from");
  const name = $derived(component.installed.label);

  async function changePreset() {
    const { installed } = component;
    if (await act(`Change preset ${preset}`, () => client.togglePreset(preset, installed, on))) onclose();
  }

  async function ownList() {
    const { type, installed } = component;
    if (await act(`Give ${runtime} its own list`, () => client.toggleOwn(runtime, type, installed, on))) onclose();
  }
</script>

<Drawer title={`${runtime} uses preset ${preset}`} width="narrow" {onclose}>
  <p>The skills of {runtime} come from preset <strong class="t">{preset}</strong>{others.length ? `, which ${listed(others)} ${others.length === 1 ? "uses" : "use"} too` : ""}. Choose what to change.</p>
  <section>
    <h3>Change the preset</h3>
    <p class="t">{verb} {name} {prep} {listed(users)}.</p>
    <button disabled={!!view.job} onclick={changePreset}>Change preset for {listed(users)}</button>
  </section>
  <section>
    <h3>Give {runtime} its own list</h3>
    <p class="t">{verb} {name} {prep} {runtime} only. {runtime} gets a copy of the preset, and later changes of the preset no longer reach it.</p>
    <button disabled={!!view.job} onclick={ownList}>Use own list for {runtime}</button>
  </section>
  <p class="steel small">No installed file changes until you install.</p>
</Drawer>

<style>
  section {
    display: grid;
    gap: 8px;
    justify-items: start;
    padding-top: 14px;
    border-top: 1px solid var(--seam);
  }
</style>
