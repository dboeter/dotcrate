<script lang="ts">
  import { splitPath, type Prefix } from "./session";

  // A path from the server, with the home or config directory prefix set
  // back so the part that differs reads first. With a short form ("~" for
  // the home directory) the prefix is shortened on screen and the whole
  // path stays in the tooltip. Review and diff surfaces pass no short
  // form, so they show every character the server sent.
  let { label, prefixes = [] }: { label: string; prefixes?: Prefix[] } = $props();

  const split = $derived(splitPath(label, prefixes));
</script>

<span class="mono path" title={label}>{#if split[0]}<span class="pre">{split[0]}</span>{/if}{split[1]}</span>

<style>
  .path {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .pre {
    opacity: 0.72;
  }
</style>
