<script lang="ts">
  import { aroundLine, markParts } from "./library";
  import Marked from "./Marked.svelte";

  // A whole file, scrolled to the line a search found.
  let { content, line, query }: { content: string; line: number; query: string } = $props();

  const cut = $derived(aroundLine(content, line));
  // the line can differ from the query: a description that runs over a
  // line break, or a file that changed since the search
  const found = $derived(markParts(cut.line, query).some((p) => p.match));

  /** Scrolls the panel around the file and nothing else: scrollIntoView would move the list beside it too. */
  function bringIntoView(node: HTMLElement) {
    let box = node.parentElement;
    while (box && !/auto|scroll/.test(getComputedStyle(box).overflowY)) box = box.parentElement;
    if (!box) return;
    const line = (node.querySelector("mark") ?? node).getBoundingClientRect();
    box.scrollTop += line.top - box.getBoundingClientRect().top - box.clientHeight / 2;
  }
</script>

<p class="steel small">{found ? `The match is on line ${line}.` : `The match is at line ${line}.`}</p>
<pre>{cut.before}<span class="hit" data-testid="matching-line" use:bringIntoView><Marked text={cut.line} {query} /></span>{cut.after}</pre>

<style>
  pre {
    width: 100%;
    line-height: 19px;
  }
  .hit {
    background: var(--load-wash);
    box-shadow: -4px 0 0 var(--load-edge);
  }
</style>
