<script lang="ts">
  import type { Component } from "../api/types";
  import type { SameNames } from "../lib/library";
  import { listed } from "../lib/presets";
  import { href } from "../lib/route";
  import { typeName } from "../lib/session";

  // Says which other components share this one's name. Two that install
  // under one name are an error that blocks install; two that only ship
  // under one name are fine, but easy to mix up.
  let { component, names, namesKnown }: {
    component: Component;
    names: SameNames;
    /** False when an override cannot be applied: installed names are shipped names then. */
    namesKnown: boolean;
  } = $props();

  const others = $derived(listed(names.clash.map((o) => o.key.label)));
</script>

{#if names.clash.length && !namesKnown}
  <p class="callout small t">Same name as {others}. An override in install.yml cannot be applied, so the installed names are not known. <a href={href("install", "checks")}>Fix that error</a> first.</p>
{:else if names.clash.length}
  <p class="callout bad small t" data-testid="clash">{others} also {names.clash.length === 1 ? "installs" : "install"} as {component.installed.label}. This blocks install. {component.type === "hooks" ? `A ${typeName("hooks")} cannot be renamed, so keep only one.` : "Rename all but one."}</p>
{/if}
{#if namesKnown}
  {#each names.namesake as o (o.id)}
    <p class="steel small t">Same name as {o.key.label}, which installs as {o.installed.label}.</p>
  {/each}
{/if}
