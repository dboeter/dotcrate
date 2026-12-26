<script lang="ts">
  import type { ComponentType, State } from "../api/types";
  import { cellText } from "../lib/grid";
  import type { LibraryView, Show } from "../lib/libraryview.svelte";
  import { changesOf } from "../lib/changes";
  import { canReview, capital, typeName } from "../lib/session";
  import { byTag, untagged } from "../lib/tags";

  // What the list shows, and what its marks mean.
  let { session, library, types, type, origins, origin, tag, filtered }: {
    session: State;
    library: LibraryView;
    types: ComponentType[];
    origins: string[];
    /** The filters as they apply: a type, origin or tag that is gone from the config filters nothing. */
    type: ComponentType;
    origin: string;
    tag: string;
    /** Whether any of them applies. */
    filtered: boolean;
  } = $props();

  const all = $derived(session.components);
  const ofType = $derived(all.filter((c) => !type || c.type === type));
  const tabs = $derived(["", ...types]);
  const tags = $derived(byTag(ofType));

  const shows = $derived.by(() => {
    const changing = new Set(changesOf(session).map((c) => c.componentId));
    const list: [Show, string, number][] = [
      ["review", "Needs review", ofType.filter(canReview).length],
      ["refused", "Cannot be approved", ofType.filter((c) => c.selected && c.approval === "refused").length],
      ["update", "Has an update", ofType.filter((c) => c.update).length],
      ["change", "Changes with the next install", ofType.filter((c) => changing.has(c.id)).length],
      ["unused", "On no runtime", ofType.filter((c) => !c.selected).length],
    ];
    return list.filter(([show, , n]) => n || show === library.show);
  });

  function onTabKey(e: KeyboardEvent) {
    const at = tabs.indexOf(type);
    const to: Record<string, number> = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: -1 };
    if (!(e.key in to)) return;
    e.preventDefault();
    library.type = tabs.at((to[e.key] ?? 0) % tabs.length) ?? "";
    queueMicrotask(() => document.getElementById(`type-${library.type}`)?.focus());
  }

  const legend = ["in", "add", "change", "remove", "off"] as const;
</script>

<div class="head">
  <h1>Components</h1>
  <ul class="legend push" aria-label="What the marks mean">
    {#each legend as mark (mark)}
      <li><span class="crate {mark}" aria-hidden="true"></span>{cellText[mark].replace(" with the next install", "")}</li>
    {/each}
  </ul>
</div>

<div class="bar">
  <div class="tabs" role="tablist" aria-label="Component type">
    {#each tabs as t (t)}
      <button id={`type-${t}`} role="tab" aria-selected={t === type} aria-controls="components-panel" tabindex={t === type ? 0 : -1} onkeydown={onTabKey} onclick={() => (library.type = t)}>
        {t ? capital(typeName(t, 2)) : "All"}
        <span class="num">{t ? all.filter((c) => c.type === t).length : all.length}</span>
      </button>
    {/each}
  </div>
  <div class="narrow">
    <input type="search" placeholder="Search names, descriptions and files" aria-label="Search components" bind:value={library.query} />
    {#if shows.length}
      <select aria-label="Show" bind:value={library.show}>
        <option value="">Any state</option>
        {#each shows as [show, label, n] (show)}<option value={show}>{label} ({n})</option>{/each}
      </select>
    {/if}
    <select aria-label="Runtime" bind:value={library.runtime}>
      <option value="">Any runtime</option>
      {#each session.runtimes as rt (rt.name)}<option value={rt.name}>On {rt.name}</option>{/each}
    </select>
    {#if origins.length > 1 || origin}
      <select aria-label="Origin" value={origin} onchange={(e) => (library.origin = e.currentTarget.value)}>
        <option value="">Any origin</option>
        {#each origins as o (o)}<option value={o}>From {o}</option>{/each}
      </select>
    {/if}
    {#if all.some((c) => c.tags.length)}
      <select aria-label="Tag" value={tag} onchange={(e) => (library.tag = e.currentTarget.value)}>
        <option value="">Any tag</option>
        <option value={untagged}>No tags ({ofType.filter((c) => !c.tags.length).length})</option>
        {#if tag && tag !== untagged && !tags.some(([t]) => t === tag)}<option value={tag}>{tag} (0)</option>{/if}
        {#each tags as [t, n] (t)}<option value={t}>{t} ({n})</option>{/each}
      </select>
    {/if}
    {#if filtered}<button class="plain" onclick={() => library.clear()}>Clear filters</button>{/if}
  </div>
</div>

<style>
  .legend {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 18px;
    margin-block: 0;
    padding: 0;
    list-style: none;
    font-size: var(--small);
    color: var(--steel);
  }
  .legend li {
    display: flex;
    align-items: center;
    gap: 7px;
  }
  .legend .crate {
    transform: scale(0.8);
    margin: -2px;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px 24px;
    margin-bottom: 12px;
  }
  .narrow {
    flex: 1 1 520px;
    min-width: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
  }
  .narrow input {
    flex: 1 1 240px;
    max-width: 380px;
  }
  .narrow select {
    max-width: min(100%, 220px);
  }
  @media (max-width: 720px) {
    .legend {
      margin-left: 0;
      gap: 2px 14px;
    }
    .narrow {
      justify-content: flex-start;
    }
    .narrow input {
      flex-basis: 100%;
      max-width: none;
    }
    .narrow select {
      flex: 1 1 130px;
    }
  }
</style>
