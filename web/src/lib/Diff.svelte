<script lang="ts">
  import { scrollable } from "./scrollable";
  import type { FileDiff, FileChange } from "../api/types";
  import type { SvelteSet } from "svelte/reactivity";
  import Icon from "./Icon.svelte";

  // One file diff per entry, as FileDiff.Unified shows it (gui.md, Frontend): a CRLF
  // line is marked, and so is a last line without an ending, so a change
  // of line ending alone is visible. A side with a SHA-256 shows its
  // size and hash, whatever `binary` says.
  // `from` and `to`, when set, name the two sides compared, above the files
  // `collapsed`, when set, makes each file with lines collapsible: it holds
  // the paths whose lines are hidden. The path, change and sizes stay, so
  // a collapsed file still says what changed.
  let { files, empty = "No differences.", from, to, collapsed }: { files: FileDiff[]; empty?: string; from?: string; to?: string; collapsed?: SvelteSet<string> } = $props();

  function toggle(path: string) {
    if (!collapsed) return;
    if (collapsed.has(path)) collapsed.delete(path);
    else collapsed.add(path);
  }

  const tone: Record<FileChange, string> = { added: "positive", removed: "negative", changed: "accent", unchanged: "" };
</script>

{#if from !== undefined || to !== undefined}
  <p class="muted compared line-scroll" use:scrollable={"Compared files"}>old: <span class="t mono">{from || "(nothing)"}</span> · new: <span class="t mono">{to || "(nothing)"}</span></p>
{/if}
{#if files.length === 0}
  <div class="empty">{empty}</div>
{/if}
<div class="files">
{#each files as f, i (i)}
  {@const shut = collapsed?.has(f.path) ?? false}
  <section class="file" use:scrollable={`Diff of ${f.path}`}>
    <div class="head">
      {#if collapsed && f.lines.length > 0}
        <button class="text small toggle" class:shut aria-expanded={!shut} aria-label={f.path} title={shut ? "Expand" : "Collapse"} onclick={() => toggle(f.path)}><Icon name="chevron" /></button>
      {/if}
      <span class="t mono name" use:scrollable={`File ${f.path}`}>{f.path}</span>
      <span class="pill {tone[f.change]}">{f.change}</span>
    </div>
    {#if f.oldSha256}
      <div class="mono sum">old: <span class="t">{f.oldSize} bytes, SHA-256 {f.oldSha256}</span></div>
    {/if}
    {#if f.newSha256}
      <div class="mono sum">new: <span class="t">{f.newSize} bytes, SHA-256 {f.newSha256}</span></div>
    {/if}
    {#if f.lines.length > 0 && !shut}
      <div class="lines mono">
        {#each f.lines as l, j (j)}
          <div class="line" class:add={l.op === "+"} class:del={l.op === "-"}>
            <span class="ln num">{l.oldLine || ""}</span><span class="ln num">{l.newLine || ""}</span><span class="t">{l.op}{l.text}</span>{#if l.eol === "crlf"}<span class="eol" title="CRLF line ending">&#x240d;</span>{/if}
          </div>
          {#if l.eol === "none"}
            <div class="line nonl"><span class="ln"></span><span class="ln"></span><span class="t">\ No newline at end of file</span></div>
          {/if}
        {/each}
      </div>
    {/if}
  </section>
{/each}
</div>

<style>
  /* one line that scrolls, never wraps, on a phone too */
  .compared {
    white-space: nowrap;
    overflow-x: auto;
  }
  .file {
    border: 1px solid var(--border);
    border-radius: var(--radius-card);
    background: var(--surface);
    overflow: auto;
  }
  /* the files are one block, so a parent grid's gap does not add to theirs */
  .files {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
  }
  .files:empty {
    display: none;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 12px;
    background: var(--raised);
    border-bottom: 1px solid var(--border);
    position: sticky;
    left: 0;
  }
  .name {
    font-weight: 500;
    min-width: 0;
    overflow-x: auto;
    padding: 2px 8px 2px 6px;
    margin: -2px 0 -2px -6px;
    scrollbar-width: thin;
  }
  .head .pill {
    flex: none;
  }
  /* the pill keeps the right edge: the name takes the space between */
  .head .name {
    flex: 1;
  }
  .toggle {
    flex: none;
    padding: 2px;
    margin: -2px 0 -2px -4px;
  }
  .toggle.shut :global(.icon) {
    transform: rotate(-90deg);
  }
  /* label and value stay on one line, and the rule runs the full width
     when the file scrolls sideways */
  .sum {
    padding: 6px 12px;
    border-bottom: 1px solid var(--rule);
    color: var(--muted);
    white-space: nowrap;
    min-width: max-content;
  }
  .lines {
    padding: 4px 0;
    line-height: 20px;
    min-width: max-content;
  }
  .line {
    display: flex;
    padding-right: 12px;
  }
  .ln {
    display: inline-block;
    flex: none;
    width: 3.5em;
    padding-right: 8px;
    text-align: right;
    color: var(--muted);
    user-select: none;
  }
  .add {
    background: var(--add-bg);
  }
  .del {
    background: var(--del-bg);
  }
  /* on a phone the diff card meets the sheet edge: keep its header text on the 16px margin */
  @media (max-width: 600px) {
    .head,
    .sum {
      padding-left: 16px;
      padding-right: 16px;
    }
  }
  .eol,
  .nonl {
    color: var(--warning);
  }
</style>
