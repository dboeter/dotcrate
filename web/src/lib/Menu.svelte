<script lang="ts" module>
  export interface MenuItem {
    label: string;
    run: () => void;
    disabled?: boolean;
    danger?: boolean;
  }
</script>

<script lang="ts">
  import { tick, type Snippet } from "svelte";
  import type { HTMLButtonAttributes } from "svelte/elements";

  // A button that opens a list of actions. `null` in the items is a divider.
  let { label, items, children, ...rest }: { label: string; items: (MenuItem | null)[]; children: Snippet } & HTMLButtonAttributes = $props();

  let open = $state(false);
  let root: HTMLElement;
  let trigger: HTMLButtonElement;
  let list = $state<HTMLElement | null>(null);

  const choices = () => [...(list?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)') ?? [])];

  async function toggle() {
    open = !open;
    if (!open) return;
    await tick();
    choices()[0]?.focus();
  }

  function close(back: boolean) {
    open = false;
    if (back) trigger.focus();
  }

  function onKey(e: KeyboardEvent) {
    const all = choices();
    // -1 when the menu itself has the focus, after a click on its edge
    const at = all.indexOf(document.activeElement as HTMLButtonElement);
    const to: Record<string, number> = { ArrowDown: at + 1, ArrowUp: Math.max(at, 0) - 1, Home: 0, End: -1 };
    if (e.key === "Escape") {
      e.stopPropagation();
      close(true);
    } else if (e.key === "Tab") {
      close(false);
    } else if (e.key in to) {
      e.preventDefault();
      all.at((to[e.key] ?? 0) % all.length)?.focus();
    }
  }

  $effect(() => {
    if (!open) return;
    const outside = (e: PointerEvent) => {
      if (!root.contains(e.target as Node)) close(false);
    };
    window.addEventListener("pointerdown", outside);
    return () => window.removeEventListener("pointerdown", outside);
  });
</script>

<div class="menu-root" bind:this={root}>
  <button {...rest} type="button" aria-label={label} aria-haspopup="menu" aria-expanded={open} bind:this={trigger} onclick={toggle}>
    {@render children()}
  </button>
  {#if open}
    <div class="menu" role="menu" aria-label={label} tabindex="-1" bind:this={list} onkeydown={onKey}>
      {#each items as item, i (i)}
        {#if item}
          <button
            type="button"
            role="menuitem"
            class:danger={item.danger}
            disabled={item.disabled}
            onclick={() => {
              close(true);
              item.run();
            }}>{item.label}</button
          >
        {:else}
          <div role="separator"></div>
        {/if}
      {/each}
    </div>
  {/if}
</div>

<style>
  .menu-root {
    position: relative;
    display: inline-block;
    max-width: 100%;
  }
  .menu {
    position: absolute;
    top: calc(100% + 4px);
    right: 0;
    z-index: 25;
    min-width: 210px;
    max-width: min(320px, calc(100vw - 24px));
    padding: 4px;
    display: grid;
    border: 1px solid var(--edge);
    border-radius: var(--round);
    background: var(--board);
    box-shadow: 0 6px 18px rgb(11 29 51 / 0.22);
  }
  .menu [role="menuitem"] {
    justify-content: flex-start;
    min-height: 32px;
    padding: 4px 10px;
    border: none;
    border-radius: 2px;
    background: none;
    color: var(--ink);
    font-size: 15px;
    font-weight: 400;
    text-align: left;
  }
  .menu [role="menuitem"]:hover:not(:disabled),
  .menu [role="menuitem"]:focus-visible {
    background: var(--ink);
    color: var(--board);
    outline: none;
  }
  .menu [role="menuitem"]:disabled {
    color: var(--steel);
  }
  .menu .danger:not(:disabled) {
    color: var(--bad);
  }
  .menu .danger:hover:not(:disabled),
  .menu .danger:focus-visible {
    background: var(--bad);
    color: var(--board);
  }
  .menu [role="separator"] {
    height: 1px;
    margin: 4px 0;
    background: var(--seam);
  }
</style>
