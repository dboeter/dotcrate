<script lang="ts">
  import type { Snippet } from "svelte";
  import Icon from "./Icon.svelte";
  import { notice } from "./notice.svelte";
  import { scrollable } from "./scrollable";
  import { trap } from "./trap";

  // A panel over the page, for what a screen refers to: a file, a report,
  // a question. What a person comes to do has a screen of its own.
  let { title, path, width = "wide", onclose, children }: {
    title: string;
    path?: string;
    width?: "narrow" | "wide";
    onclose: () => void;
    children: Snippet;
  } = $props();
</script>

<button class="scrim" tabindex="-1" aria-label="Close panel" onclick={onclose}></button>
<div class="drawer" class:narrow={width === "narrow"} use:trap={{ active: true, onclose }} role="dialog" aria-modal="true" aria-label={path ? `${title}: ${path}` : title}>
  <div class="top">
    <div class="names">
      <h2 class="t">{title}</h2>
      {#if path}<p class="mono steel t">{path}</p>{/if}
    </div>
    <button class="icon" data-autofocus onclick={onclose} aria-label="Close"><Icon name="close" /></button>
  </div>
  <div class="body" class:with-notice={!!notice.text} use:scrollable={"Contents"}>
    {@render children()}
  </div>
</div>

<style>
  .scrim,
  .scrim:hover:not(:disabled) {
    position: fixed;
    inset: 0;
    z-index: 30;
    border: none;
    border-radius: 0;
    background: var(--scrim);
    cursor: default;
  }
  .drawer {
    position: fixed;
    top: 0;
    right: 0;
    bottom: 0;
    z-index: 31;
    width: min(860px, 100vw);
    display: flex;
    flex-direction: column;
    background: var(--board);
    animation: slide 140ms ease-out;
  }
  .drawer.narrow {
    width: min(440px, 100vw);
  }
  .top {
    display: flex;
    align-items: flex-start;
    gap: 12px;
    padding: 14px 14px 12px 20px;
    border-bottom: 1px solid var(--seam);
  }
  .names {
    flex: 1;
    min-width: 0;
  }
  .body {
    flex: 1;
    overflow: auto;
    padding: 16px 20px 24px;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
    align-content: start;
  }
  .body.with-notice {
    padding-bottom: 110px;
  }
  @keyframes slide {
    from {
      transform: translateX(24px);
      opacity: 0;
    }
  }
  @media (max-width: 720px) {
    .top {
      padding-left: 16px;
    }
    .body {
      padding: 14px 16px 24px;
    }
  }
</style>
