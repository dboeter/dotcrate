<script lang="ts" module>
  export type IconName = "close" | "refresh" | "chevron" | "more" | "plus" | "check";
</script>

<script lang="ts">
  // Crisp 15px stroke icons drawn as inline SVG elements (CSP forbids data: URIs).
  let { name }: { name: IconName } = $props();
</script>

<svg class="icon" width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
  {#if name === "close"}
    <path d="m4.25 4.25 7.5 7.5M11.75 4.25l-7.5 7.5" />
  {:else if name === "refresh"}
    <path d="M13 8a5 5 0 1 1-1.46-3.54" /><path d="M13 2.75v2.75h-2.75" />
  {:else if name === "chevron"}
    <path d="m4.5 6 3.5 3.5L11.5 6" />
  {:else if name === "more"}
    <circle cx="3.5" cy="8" r="1" fill="currentColor" stroke="none" />
    <circle cx="8" cy="8" r="1" fill="currentColor" stroke="none" />
    <circle cx="12.5" cy="8" r="1" fill="currentColor" stroke="none" />
  {:else if name === "plus"}
    <path d="M8 3.25v9.5M3.25 8h9.5" />
  {:else if name === "check"}
    <path d="m3.5 8.25 3 3 6-6.5" />
  {/if}
</svg>

<style>
  .icon {
    flex: none;
    display: block;
  }
</style>
