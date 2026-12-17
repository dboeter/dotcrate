<script lang="ts">
  import type { Finding } from "../api/types";
  import Path from "./Path.svelte";
  import type { Prefix } from "./session";

  let { findings, prefixes = [], empty = "No issues found." }: { findings: Finding[]; prefixes?: Prefix[]; empty?: string } = $props();
</script>

{#if findings.length === 0}
  <p class="empty">{empty}</p>
{:else}
  <div class="scroll group-card">
    <table>
      <thead><tr><th>Level</th><th>Check</th><th>Details</th></tr></thead>
      <tbody>
        {#each findings as f, i (i)}
          <tr>
            <td class="lvl">
              <span class="pill" class:negative={f.level === "error" && !f.unselected} class:warning={f.level === "warning"}>{f.level}</span>
              {#if f.unselected}<div class="muted small" title="Not selected by any runtime; does not block install.">not selected</div>{/if}
            </td>
            <td class="t muted gate">{f.gate}</td>
            <td class="finding">
              <div class="t line" tabindex="-1">{f.message}</div>
              {#if f.path}<div class="line where" tabindex="-1"><Path label={f.path.label} {prefixes} /></div>{/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<style>
  .scroll {
    overflow-x: auto;
  }
  .lvl {
    white-space: nowrap;
  }
  .small {
    font-size: 11px;
    margin-top: 3px;
  }
  .gate {
    white-space: nowrap;
  }
  .finding {
    width: 100%;
    max-width: 0;
  }
  .line {
    overflow-x: auto;
  }
  .where {
    margin-top: 2px;
    font-size: var(--fs-small);
    color: var(--muted);
  }
  @media (max-width: 780px) {
    thead {
      display: none;
    }
    table,
    tbody {
      display: block;
    }
    tr {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 4px 10px;
      padding: 12px 14px;
      border-bottom: 1px solid var(--rule);
    }
    tr:last-child {
      border-bottom: none;
    }
    td {
      display: block;
      padding: 0;
      border: none;
    }
    .finding {
      flex-basis: 100%;
      max-width: 100%;
      min-width: 0;
    }
  }
</style>
