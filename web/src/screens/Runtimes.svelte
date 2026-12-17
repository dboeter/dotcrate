<script lang="ts">
  import type { Client } from "../api/client";
  import type { State } from "../api/types";
  import Path from "../lib/Path.svelte";
  import { listed } from "../lib/presets";
  import { plural, shortPaths } from "../lib/session";
  import type { View } from "../lib/view";
  import RuntimePreset from "./RuntimePreset.svelte";

  let { client, view, session, onfiles }: { client: Client; view: View; session: State; onfiles: (runtime: string) => void } = $props();
  const prefixes = $derived(shortPaths(session));
</script>

<div class="page-head">
  <div>
    <h1>Runtimes</h1>
    <p class="subhead">Manage selections in <a href="#components">Components</a>. Choose presets and inspect installed files here.</p>
  </div>
</div>
<div class="runtimes">
  {#each session.runtimes as rt (rt.name)}
    {@const files = session.status.filter(f => f.owner === rt.name)}
    {@const drifted = files.filter(f => f.code !== "OK")}
    {@const selected = session.components.filter(c => c.runtimes[rt.name] === "included")}
    {@const records = session.records.filter(r => r.owner === rt.name)}
    <section class="card">
      <header>
        <h2>{rt.name}</h2>
        {#if !rt.installed}<span class="muted">Folder absent</span>
        {:else if drifted.length}<span class="pill warning">{drifted.length} differ</span>
        {:else if files.length}<span class="pill positive">In sync</span>{/if}
      </header>
      <p>{plural(selected.length, "component")} · {plural(files.length, "file")}</p>
      {#if rt.types.includes("skills")}<RuntimePreset {client} {view} {session} runtime={rt} />{/if}
      <div class="names">
        {#each selected as c (c.id)}<span class="pill t">{c.installed.label}</span>{/each}
      </div>
      {#each records.filter(r => !r.component) as record, i (i)}
        <p class="line-scroll"><span class="t">{record.renderer || record.kind}</span> · <Path label={record.destination.label} {prefixes} /></p>
      {/each}
      {#if files.length}
        <button class="small" onclick={() => onfiles(rt.name)}>Inspect files</button>
      {/if}
    </section>
  {/each}
</div>

{#if session.presets.length}
  <h2 class="presets-head">Presets</h2>
  <p class="muted">A preset is one list of skills that several runtimes can use. Define it under <code>presets:</code> in install.yml.</p>
  <div class="runtimes">
    {#each session.presets as p (p.name)}
      <section class="card" aria-label={`Preset ${p.name}`}>
        <header><h3>{p.name}</h3></header>
        <p>{p.runtimes.length ? `Used by ${listed(p.runtimes)}` : "No runtime uses it"} · {p.list.mode === "all" ? "all skills" : "a list"}{#if p.list.exclude.length}, except <span class="t">{p.list.exclude.map((r) => r.label).join(", ")}</span>{/if}</p>
        {#if p.problem}<p class="error t">{p.problem}</p>{/if}
        <div class="names">
          {#each p.selects as skill, i (i)}<span class="pill t">{skill.label}</span>{/each}
        </div>
      </section>
    {/each}
  </div>
{/if}

<style>
  .presets-head { margin-top: 28px; }
  .runtimes { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr)); gap: 14px; align-items: start; }
  section { min-width: 0; }
  header, .names { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  header { justify-content: space-between; }
  .names { overflow: auto; }
  p, button { margin: 12px 0; }
</style>
