<script lang="ts" module>
  export type IconName = "close" | "refresh" | "chevron" | "back" | "more" | "search";
</script>

<script lang="ts">
  // Stroke icons drawn inline: the content security policy blocks data: URIs.
  let { name }: { name: IconName } = $props();
</script>

<svg class="icon" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true">
  {#if name === "close"}
    <path d="m3.5 3.5 9 9M12.5 3.5l-9 9" />
  {:else if name === "refresh"}
    <path d="M13.25 8A5.25 5.25 0 1 1 11.6 4.2" /><path d="M13.25 1.75v3.5h-3.5" />
  {:else if name === "chevron"}
    <path d="m4 6 4 4 4-4" />
  {:else if name === "back"}
    <path d="m10 3.5-4.5 4.5 4.5 4.5" />
  {:else if name === "more"}
    <path stroke-width="2.6" stroke-linecap="round" d="M3 8h.01M8 8h.01M13 8h.01" />
  {:else if name === "search"}
    <circle cx="7" cy="7" r="4.25" /><path d="m10.25 10.25 3.5 3.5" />
  {/if}
</svg>

<style>
  .icon {
    flex: none;
    display: block;
  }
</style>
