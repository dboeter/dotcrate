<script lang="ts">
  import type { FileDiff, Review, State } from "../api/types";
  import Diff from "../lib/Diff.svelte";
  import { ending } from "../lib/ending";
  import Findings from "../lib/Findings.svelte";
  import { listed } from "../lib/presets";
  import { fullPaths, typeName } from "../lib/session";

  // One component as it asks for approval: where it goes, what the checks
  // noted, and every file. onend tells when the reader reached the end.
  let { review: r, session, onend }: { review: Review; session: State; onend: () => void } = $props();

  /** Whether to compare with the files in the config instead of the last approved ones. */
  let current = $state(false);
  const files = $derived<FileDiff[]>(current ? r.current : r.files);
  const goes = $derived(r.destinations.length ? `Goes to ${listed(r.destinations)}.` : "No runtime selects it.");
  const base = $derived.by(() => {
    if (current) return "Compared with the files in your config now.";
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
        <label class="small"><input type="checkbox" bind:checked={current} /> Compare with the files in your config instead</label>
      {/if}
      <Diff {files} />
    </section>
  {/if}

  {#if r.digest}<p class="steel small">Your approval records this digest: <span class="mono t">{r.digest}</span></p>{/if}
  {#key r}<div class="end" use:ending={onend}></div>{/key}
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
  .end {
    height: 1px;
  }
</style>
