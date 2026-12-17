<script lang="ts">
  import { scrollable } from "./scrollable";
  import type { Snippet } from "svelte";
  import Icon from "./Icon.svelte";
  import { trap } from "./trap";
  import { notice } from "./notice.svelte";

  // Slide-over macOS sheet/inspector panel for diffs, previews, backups, and reports.
  let { title, path, width = "wide", onclose, children }: { title: string; path?: string; width?: "narrow" | "wide"; onclose: () => void; children: Snippet } = $props();
</script>

<button class="scrim" tabindex="-1" aria-label="Close panel" onclick={onclose}></button>
<div class="drawer" class:narrow={width === "narrow"} use:trap={{ active: true, onclose }} role="dialog" aria-modal="true" aria-label={path ? `${title}: ${path}` : title}>
  <div class="head">
    <div class="names" use:scrollable={path ? `Path ${path}` : `Title ${title}`}>
      <h2 class="t">{title}</h2>
      {#if path}<p class="path-line mono"><span class="t">{path}</span></p>{/if}
    </div>
    <button class="text close" data-autofocus onclick={onclose} aria-label="Close"><Icon name="close" /></button>
  </div>
  <div class="body" class:with-notice={!!notice.text} use:scrollable={"Contents"}>
    {@render children()}
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    width: auto;
    height: auto;
    border: none;
    border-radius: 0;
    box-shadow: none;
    background: var(--scrim);
    cursor: default;
    z-index: 30;
  }
  .scrim:hover:not(:disabled) {
    background: var(--scrim);
  }
  .drawer {
    position: fixed;
    top: 10px;
    right: 10px;
    bottom: 10px;
    width: min(780px, calc(100vw - 20px));
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 12px;
    box-shadow: var(--shadow-drawer);
    z-index: 31;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    animation: slide 160ms ease-out;
  }
  .drawer.narrow {
    width: min(440px, calc(100vw - 20px));
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 14px 18px;
    border-bottom: 1px solid var(--rule);
    background: var(--raised);
  }
  .names {
    min-width: 0;
    overflow-x: auto;
    padding: 2px 8px 2px 6px;
    margin: -2px 0 -2px -6px;
    scrollbar-width: thin;
  }
  .names h2 {
    position: sticky;
    left: 0;
  }
  .names h2,
  .path-line {
    width: max-content;
    min-width: 100%;
  }
  .names :global(.t) {
    overflow: visible;
  }
  .path-line {
    margin-top: 2px;
    color: var(--muted);
  }
  .close {
    flex: none;
    color: var(--muted);
    width: 28px;
    height: 28px;
    padding: 0;
    border-radius: 6px;
  }
  .body {
    flex: 1;
    overflow: auto;
    padding: 18px;
    display: grid;
    grid-auto-rows: max-content;
    gap: 16px;
    align-content: start;
  }
  .body.with-notice {
    padding-bottom: 96px;
  }
  .body > :global(pre) {
    overflow: visible;
  }
  @keyframes slide {
    from {
      transform: translateX(18px);
      opacity: 0;
    }
  }
  @media (max-width: 640px) {
    .drawer,
    .drawer.narrow {
      top: 0;
      right: 0;
      bottom: 0;
      width: 100vw;
      border-radius: 0;
      border: none;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .drawer {
      animation: none;
    }
  }
</style>
