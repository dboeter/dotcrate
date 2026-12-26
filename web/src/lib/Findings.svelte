<script lang="ts">
  import type { Component, Finding } from "../api/types";
  import { groupFindings, type Place } from "./findings";
  import Path from "./Path.svelte";
  import { href } from "./route";
  import { plural, type Prefix } from "./session";

  // The notes of the checks. A note that many places share stands once. An
  // error leads to the component it is in, for a caller that can name it.
  let { findings, prefixes = [], empty = "The checks found nothing.", componentOf }: {
    findings: Finding[]; prefixes?: Prefix[]; empty?: string; componentOf?: (path: string) => Component | undefined;
  } = $props();

  const groups = $derived(groupFindings(findings));
</script>

{#snippet place(p: Place, error: boolean)}
  {@const c = error ? componentOf?.(p.path.label) : undefined}
  <p class="steel small"><Path label={p.path.label} {prefixes} />{p.line ? `, line ${p.line}` : ""}{#if c}<a class="t" href={href("components", c.id)}>{`See ${c.installed.label}`}</a>{/if}</p>
{/snippet}

{#if !groups.length}
  <p class="steel">{empty}</p>
{:else}
  <ul data-testid="findings">
    {#each groups as g, i (i)}
      <li>
        <span class="level" class:bad={g.level === "error" && !g.unselected}>{g.level === "error" ? "Error" : "Warning"}</span>
        <div class="what">
          <p class="t">{g.message}<span class="steel">{g.unselected ? " (not selected on any runtime, so it does not block install)" : ""}</span></p>
          {#if g.places.length < 6}
            {#each g.places as p, j (j)}{@render place(p, g.level === "error")}{/each}
          {:else}
            <details>
              <summary>{plural(g.places.length, "place")}</summary>
              {#each g.places as p, j (j)}{@render place(p, g.level === "error")}{/each}
            </details>
          {/if}
        </div>
        <span class="steel small t">{g.gate}</span>
      </li>
    {/each}
  </ul>
{/if}

<style>
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    grid-template-columns: 68px minmax(0, 1fr) auto;
    gap: 2px 12px;
    padding: 9px 0;
    border-top: 1px solid var(--seam);
  }
  li:first-child {
    border-top: none;
  }
  .level {
    font-weight: 500;
  }
  .what {
    min-width: 0;
  }
  a {
    margin-left: 10px;
  }
  summary {
    width: max-content;
    font-size: var(--small);
    color: var(--link);
    cursor: pointer;
  }
  @media (max-width: 720px) {
    li {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    .what {
      order: 1;
      grid-column: 1 / -1;
    }
  }
</style>
