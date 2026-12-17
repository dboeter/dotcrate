<script lang="ts">
  import type { Component } from "../api/types";
  import type { SameNames } from "../lib/library";

  // Says which other components share this one's name. Two that install
  // under one name are an error that blocks install; two that only ship
  // under one name are fine, but easy to mix up.
  let { component, names, namesKnown }: {
    component: Component;
    names: SameNames;
    /** False when an override cannot be applied: installed names are shipped names then. */
    namesKnown: boolean;
  } = $props();
</script>

{#if !namesKnown}
  {#if names.clash.length}
    <p class="unknown">
      Same name as {#each names.clash as o, i (o.id)}{i ? ", " : ""}<span class="t">{o.key.label}</span>{/each}.
      An override in install.yml cannot be applied, so the installed names are not known.
      <a href="#files">Fix that error</a> first.
    </p>
  {/if}
{:else if names.clash.length}
  <p class="clash">
    <span class="pill negative">Name conflict</span>
    {#each names.clash as o, i (o.id)}{i ? ", " : ""}<span class="t">{o.key.label}</span>{/each}
    also {names.clash.length === 1 ? "installs" : "install"} as <span class="t">{component.installed.label}</span>. This blocks install.
    {component.type === "hooks" ? "Hooks cannot be renamed, so keep only one." : "Rename all but one."}
  </p>
{/if}
{#each names.namesake as o (o.id)}
  <p class="muted">Same name as <span class="t">{o.key.label}</span>, which installs as <span class="t">{o.installed.label}</span>.</p>
{/each}

<style>
  p {
    font-size: var(--fs-small);
    overflow-wrap: anywhere;
  }
  .t {
    white-space: pre-wrap;
  }
</style>
