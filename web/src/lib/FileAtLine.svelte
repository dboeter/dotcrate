<script lang="ts">
  import { aroundLine, markParts } from "./library";
  import Marked from "./Marked.svelte";

  // A whole file, scrolled to the line a search found.
  let { content, line, query }: { content: string; line: number; query: string } = $props();

  const cut = $derived(aroundLine(content, line));
  // the line can differ from the query: a description that runs over a
  // line break, or a file that changed since the search
  const found = $derived(markParts(cut.line, query).some((p) => p.match));

  function bringIntoView(node: HTMLElement) {
    (node.querySelector("mark") ?? node).scrollIntoView({ block: "center", inline: "nearest" });
  }
</script>

<p class="muted">{found ? `The match is on line ${line}.` : `The match is at line ${line}.`}</p>
<pre class="preview">{cut.before}<span class="hit-line" data-testid="matching-line" use:bringIntoView><Marked text={cut.line} {query} /></span>{cut.after}</pre>

<style>
  .preview {
    font-size: 12.5px;
    line-height: 19px;
  }
  .hit-line {
    background: var(--active);
    box-shadow: -3px 0 0 var(--accent);
  }
</style>
