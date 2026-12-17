<script lang="ts">
  import { markParts } from "./library";

  // Text from the server with each match of the query in a <mark>. The
  // text stays a text node, so nothing in it is read as HTML.
  let { text, query }: { text: string; query: string } = $props();
</script>

{#each markParts(text, query) as part, i (i)}{#if part.match}<mark>{part.text}</mark>{:else}{part.text}{/if}{/each}

<style>
  /* bold and underlined too, so the match does not rest on colour alone */
  mark {
    background: var(--pill-accent-bg);
    color: inherit;
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 2px;
    border-radius: 2px;
  }
</style>
