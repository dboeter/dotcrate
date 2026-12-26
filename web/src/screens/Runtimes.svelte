<script lang="ts">
  import type { Client } from "../api/client";
  import type { ComponentType, Preset, Runtime, State } from "../api/types";
  import { changesOf } from "../lib/changes";
  import Dock from "../lib/Dock.svelte";
  import { openWhen } from "../lib/fold";
  import { shownRuntimes } from "../lib/grid";
  import type { LibraryView } from "../lib/libraryview.svelte";
  import Path from "../lib/Path.svelte";
  import { listed, reason } from "../lib/presets";
  import { href } from "../lib/route";
  import { capital, plural, shortPaths, typeName } from "../lib/session";
  import type { View } from "../lib/view";
  import RuntimePreset from "./RuntimePreset.svelte";

  // What each runtime takes, and by which rule.
  let { client, view, session, library }: { client: Client; view: View; session: State; library: LibraryView } = $props();

  const prefixes = $derived(shortPaths(session));
  const split = $derived(shownRuntimes(session));
  const changes = $derived(changesOf(session));
  const here = (rt: Runtime, type: ComponentType) => session.components.filter((c) => c.type === type && c.runtimes[rt.name] === "included").length;
  const total = (rt: Runtime, type: ComponentType) => session.components.filter((c) => c.type === type && (c.runtimes[rt.name] ?? "unsupported") !== "unsupported").length;
  /** The rule, and with it what happens to a component you add later. */
  function rule(rt: Runtime, type: ComponentType): string {
    const list = rt.lists[type];
    if (list?.preset) return capital(reason(session, rt, type));
    if (list?.mode === "all") return `All${list.exclude.length ? ` but ${list.exclude.length}` : ""}, new ones too`;
    return list?.names.length ? "Picked by name" : "None";
  }
  /** The runtime's own files: no component decides them, install.yml does. */
  const own = (rt: Runtime) => {
    const files = new Map(session.records.filter((r) => r.owner === rt.name && !r.component).map((r) => [r.destination.ref, r]));
    return [...files.values()];
  };
  const files = (rt: Runtime) => session.status.filter((v) => v.runtime === rt.name).length;
  const pending = (rt: Runtime) => changes.filter((c) => c.runtime === rt.name).length;

  function show(rt: Runtime, type: ComponentType = "") {
    library.clear();
    library.query = "";
    library.runtime = rt.name;
    library.type = type;
    location.hash = href("components");
  }

  function choose() {
    library.clear();
    library.idle = true;
    location.hash = href("components");
  }

  const takes = (p: Preset) =>
    p.list.mode === "all" ? `All skills${p.list.exclude.length ? `, except ${listed(p.list.exclude.map((r) => r.label))}` : ", new ones too"}` : "Picked by name";
</script>

<div class="page">
  <div class="head">
    <h1>Runtimes</h1>
    <p class="steel">What each of your tools takes from the config, and by which rule.</p>
  </div>

  <div class="blocks">
    {#each split.shown as rt (rt.name)}
      <section class="board pad" aria-label={rt.name}>
        <header>
          <h2 class="stencil">{rt.name}</h2>
          {#if !rt.installed}<span class="steel small">There is no {rt.name} folder in your home directory.</span>
          {:else if pending(rt)}<a class="small" href={href("install")}>{plural(pending(rt), "change")} with the next install</a>
          {:else if files(rt)}<span class="steel small">Up to date</span>{/if}
        </header>
        <table>
          <thead class="visually-hidden"><tr><th scope="col">Type</th><th scope="col">Selected</th><th scope="col">Rule</th></tr></thead>
          <tbody>
            {#each rt.types as type (type)}
              <tr>
                <th scope="row"><button class="plain" onclick={() => show(rt, type)}>{capital(typeName(type, 2))}</button></th>
                <td class="num">{here(rt, type)} of {total(rt, type)}</td>
                <td class="steel">{rule(rt, type)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
        {#if rt.types.includes("skills") && session.presets.length}<RuntimePreset {client} {view} {session} runtime={rt} />{/if}
        {#each own(rt) as r (r.destination.ref)}
          <p class="small"><span class="steel">{r.kind === "merge" ? "Settings in" : r.kind === "seed" ? "Once written to" : "Instructions in"}</span> <Path label={r.destination.label} {prefixes} /></p>
        {/each}
        {#if files(rt)}<p><a href={href("install", "files", rt.name)}>See its files</a></p>{/if}
      </section>
    {/each}
  </div>

  {#if split.idle.length}
    <section class="board pad idle">
      <h2>Not in use</h2>
      <p>DotCrate can also install into {listed(split.idle.map((r) => r.name))}. {split.idle.length === 1 ? "It has" : "They have"} no folder in your home directory, and nothing selects {split.idle.length === 1 ? "it" : "them"}.</p>
      <p><button class="plain" onclick={choose}>Choose components for {split.idle.length === 1 ? "it" : "them"}</button></p>
    </section>
  {/if}

  {#if session.presets.length}
    <h2 class="presets">Presets</h2>
    <p class="steel">A preset is one list of skills that several runtimes can share. Define it under <code>presets:</code> in install.yml.</p>
    <div class="blocks">
      {#each session.presets as p (p.name)}
        <section class="board pad" aria-label={`Preset ${p.name}`}>
          <header>
            <h3 class="t">{p.name}</h3>
            <span class="steel small">{p.runtimes.length ? `Used by ${listed(p.runtimes)}` : "No runtime uses it"}</span>
          </header>
          {#if p.problem}<p class="bad t">{p.problem}</p>{/if}
          <p class="t">{takes(p)}</p>
          {#if p.selects.length}
            <details use:openWhen={p.selects.length < 13}>
              <summary>{plural(p.selects.length, "skill")}</summary>
              <p class="steel t">{p.selects.map((s) => s.label).join(", ")}</p>
            </details>
          {/if}
        </section>
      {/each}
    </div>
  {/if}
</div>

<Dock {client} {view} />

<style>
  .blocks {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 400px), 1fr));
    gap: 16px;
    align-items: start;
  }
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 10px;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 2px 14px;
  }
  .stencil {
    font-size: 25px;
    line-height: 30px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
  }
  tbody th {
    width: 40%;
  }
  tbody .num {
    width: 24%;
  }
  th,
  td {
    padding: 6px 12px 6px 0;
    border-top: 1px solid var(--seam);
    text-align: left;
    font-weight: 400;
    vertical-align: baseline;
  }
  td.num {
    white-space: nowrap;
  }
  .idle {
    margin-top: 16px;
    max-width: 80ch;
    gap: 6px;
  }
  .presets {
    margin-top: 28px;
  }
  .presets + p {
    margin-bottom: 10px;
  }
  summary {
    cursor: pointer;
  }
</style>
