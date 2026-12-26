<script lang="ts">
  import { untrack } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import type { DiffLine, FileDiff } from "../api/types";
  import { countsOf, spansOf } from "./difflines";
  import Icon from "./Icon.svelte";
  import { Folds } from "./reading.svelte";

  // The files of a comparison, open for reading. A new or removed file
  // shows as its own text; a changed one with a few lines around each
  // change. What is folded says how much it holds. A CRLF line is marked,
  // and so is a last line without an ending, so a change of line ending
  // alone is visible. A side with a SHA-256 shows its size and hash,
  // whatever `binary` says. `from` and `to` name the two sides, and `bare`
  // leaves out the names of the files, for a caller that shows them. A
  // review brings its own `folds`, because an approval depends on them.
  let { files, empty = "No differences.", from, to, bare = false, folds }: {
    files: FileDiff[]; empty?: string; from?: string; to?: string; bare?: boolean; folds?: Folds;
  } = $props();

  const fold = $derived(folds ?? new Folds(files));
  /** The runs of unchanged lines a person opened, by file and place. */
  const opened = $derived.by(() => {
    void files;
    return untrack(() => new SvelteSet<string>());
  });

  function summary(f: FileDiff): string {
    const { added, removed } = countsOf(f);
    if (f.change === "added") return f.lines.length ? `new file, ${added} ${added === 1 ? "line" : "lines"}` : "new file";
    if (f.change === "removed") return f.lines.length ? `removed, ${removed} ${removed === 1 ? "line" : "lines"}` : "removed";
    if (f.change === "unchanged") return "no change";
    return f.lines.length ? `+${added} −${removed}` : "changed";
  }
</script>

{#snippet row(l: DiffLine, whole: boolean)}
  <div class="line" class:add={l.op === "+" && !whole} class:del={l.op === "-" && !whole}>
    {#if !whole}<span class="n num">{l.oldLine || ""}</span>{/if}<span class="n num">{(whole ? l.newLine || l.oldLine : l.newLine) || ""}</span>{#if !whole}<span class="op">{l.op}</span>{/if}<span class="text">{l.text}{#if l.eol === "crlf"}<span class="eol" title="CRLF line ending">&#x240d;</span>{/if}</span>
  </div>
  {#if l.eol === "none"}<p class="nonl">\ No newline at end of file</p>{/if}
{/snippet}

{#if from !== undefined || to !== undefined}
  <p class="steel small t">From {from || "nothing"} to {to || "nothing"}.</p>
{/if}
{#if files.length === 0}<p class="steel">{empty}</p>{/if}
<div class="files">
  {#each files as f, i (i)}
    {@const shut = fold.shut.has(f.path)}
    {@const whole = f.change === "added" || f.change === "removed"}
    <section class="file" data-testid="file" aria-label={f.path}>
      {#if bare}{:else if f.lines.length}
        <button class="top" aria-expanded={!shut} data-unread={fold.unread.has(f.path) || undefined} onclick={() => fold.flip(f.path)}>
          <span class="turn" class:shut><Icon name="chevron" /></span><span class="mono t path">{f.path}</span><span class="sum {f.change}">{summary(f)}</span>
        </button>
      {:else}
        <div class="top"><span class="mono t path">{f.path}</span><span class="sum {f.change}">{summary(f)}</span></div>
      {/if}
      {#if f.oldSha256}<p class="mono t side">old: {f.oldSize} bytes, SHA-256 {f.oldSha256}</p>{/if}
      {#if f.newSha256}<p class="mono t side">new: {f.newSize} bytes, SHA-256 {f.newSha256}</p>{/if}
      {#if f.lines.length && !shut}
        <div class="lines mono">
          {#if whole}
            {#each f.lines as l, j (j)}{@render row(l, true)}{/each}
          {:else}
            {#each spansOf(f.lines) as span, j (j)}
              {#if span.folded && !opened.has(`${i}/${j}`)}
                <button class="gap" onclick={() => opened.add(`${i}/${j}`)}>Show {span.lines.length} unchanged lines</button>
              {:else}
                {#each span.lines as l, k (k)}{@render row(l, false)}{/each}
              {/if}
            {/each}
          {/if}
        </div>
      {/if}
    </section>
  {/each}
</div>

<style>
  .files {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
  }
  .files:empty {
    display: none;
  }
  .file {
    border-radius: var(--round);
    background: var(--board);
    outline: 1px solid var(--seam);
  }
  /* the name of the file stays in sight while its lines go by */
  .top,
  button.top:hover:not(:disabled) {
    position: sticky;
    top: var(--stick, 0px);
    z-index: 1;
    width: 100%;
    min-height: 36px;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 9px;
    padding: 5px 12px;
    border: none;
    border-bottom: 1px solid var(--seam);
    border-radius: var(--round) var(--round) 0 0;
    background: var(--inset);
    text-align: left;
  }
  .turn {
    flex: none;
    transition: transform 120ms ease-out;
  }
  .turn.shut {
    transform: rotate(-90deg);
  }
  .path {
    flex: 1;
    min-width: 0;
    font-weight: 500;
  }
  .sum {
    flex: none;
    font-size: var(--small);
    font-weight: 400;
    color: var(--steel);
  }
  .sum.removed {
    color: var(--bad);
  }
  .side {
    padding: 6px 12px;
    border-bottom: 1px solid var(--seam);
    color: var(--steel);
  }
  .lines {
    padding: 6px 0;
    line-height: 19px;
  }
  .line {
    display: flex;
    padding-right: 12px;
  }
  .n,
  .op {
    flex: none;
    width: 4.2em;
    padding-right: 1em;
    text-align: right;
    color: var(--steel);
    user-select: none;
  }
  .op {
    width: 1.5em;
    padding: 0;
    text-align: left;
    color: inherit;
  }
  .text {
    flex: 1;
    min-width: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    tab-size: 4;
  }
  .add {
    background: var(--add);
  }
  .del {
    background: var(--del);
  }
  .gap {
    width: 100%;
    min-height: 26px;
    margin: 4px 0;
    padding: 2px 12px;
    border: none;
    border-radius: 0;
    background: var(--inset);
    color: var(--link);
    font: 13px / 20px var(--font);
  }
  .eol,
  .nonl {
    color: var(--steel);
  }
  .nonl {
    padding-left: 12px;
  }
  @media (max-width: 720px) {
    .n {
      width: 3.2em;
      padding-right: 0.7em;
    }
    .line:not(:has(.op)) .n {
      width: 3.6em;
    }
  }
</style>
