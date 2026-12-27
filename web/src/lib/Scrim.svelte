<script lang="ts">
  import { Rest } from "./rest.svelte";

  // What lies between a panel and the page under it. A click on it closes
  // the panel, but not the second click of the double click that opened it.
  let { label, onclose }: { label: string; onclose: () => void } = $props();

  const rest = new Rest();
</script>

<button {@attach rest.start} tabindex="-1" aria-label={label} onclick={() => rest.on || onclose()}></button>

<style>
  button,
  button:hover:not(:disabled) {
    position: fixed;
    inset: 0;
    z-index: 30;
    border: none;
    border-radius: 0;
    background: var(--scrim);
    cursor: default;
  }
</style>
