<script lang="ts">
  import type { State } from "../api/types";
  import Diff from "../lib/Diff.svelte";
  import Findings from "../lib/Findings.svelte";
  import { listed } from "../lib/presets";
  import type { ReadingState } from "../lib/reading.svelte";
  import { fullPaths, plural, typeName } from "../lib/session";

  // One component as it asks for approval: where it goes, what the checks
  // noted, and every file.
  let { reading, session }: { reading: ReadingState; session: State } = $props();

  // Nobody reacts to a new component this soon. A click that comes sooner,
  // such as the second one of a double click, was meant for the one before.
  const settle = 300;
  $effect(() => {
    const timer = setTimeout(() => (reading.settled = true), settle);
    return () => clearTimeout(timer);
  });

  const r = $derived(reading.review);
  const closed = $derived(reading.folds.unread.size);
  const goes = $derived(r.destinations.length ? `Goes to ${listed(r.destinations)}.` : "No runtime selects it.");
  const base = $derived.by(() => {
    if (reading.current) return "Compared with the files in your config now. This can leave out lines you never approved.";
    if (r.update) return r.baseLabel ? `Compared with ${r.baseLabel}.` : "You never approved an earlier version, so these are all of its files.";
    return r.base ? `Changes since the copy you approved, ${r.base}.` : "You never approved an earlier version, so these are all of its files.";
  });
</script>

<article data-testid="review">
  <header>
    <h2 class="t">{r.key.label}</h2>
    <p class="steel">A {typeName(r.type)} from <span class="t">{r.source}</span>. {goes}</p>
  </header>

  {#if r.refused}
    <p class="callout bad t">This cannot be approved: {r.refused}</p>
  {/if}

  {#if r.findings.length}
    <section>
      <h3>Notes from the checks</h3>
      <div class="board notes"><Findings findings={r.findings} prefixes={fullPaths(session)} /></div>
    </section>
  {/if}

  {#if !r.refused || r.files.length}
    <section>
      <h3>Files</h3>
      <p class="steel small t">{base}</p>
      {#if r.current.length}
        <label class="small"><input type="checkbox" bind:checked={reading.current} /> Compare with the files in your config instead</label>
      {/if}
      {#if closed}
        <p class="steel small">This review is long, so {plural(closed, "file")} {closed === 1 ? "is" : "are"} still closed. <button class="plain" onclick={() => reading.folds.openAll()}>{closed === 1 ? "Open it" : "Open them all"}</button></p>
      {/if}
      <Diff files={reading.files} folds={reading.folds} />
    </section>
  {/if}

  {#if r.digest}<p class="steel small">Your approval records this digest: <span class="mono t">{r.digest}</span></p>{/if}
</article>

<style>
  article,
  section,
  header {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
    /* the names of the files stop under the rail */
    --stick: var(--rail-h);
  }
  article {
    gap: 20px;
  }
  .notes {
    padding: 2px 14px;
  }
</style>
