<script lang="ts">
  import { scrollable } from "./scrollable";
  import type { Client } from "../api/client";
  import type { Change, ChangeKind, DiffResponse, Finished } from "../api/types";
  import Diff from "./Diff.svelte";
  import Drawer from "./Drawer.svelte";
  import Findings from "./Findings.svelte";
  import { act } from "./notice.svelte";
  import { shortPaths } from "./session";
  import type { View } from "./view";

  // Result of a run or add job, rendered inside a drawer or inline sheet.
  let { result, client, view }: { result: Finished; client: Client; view: View } = $props();
  const report = $derived(result.report);
  const prefixes = $derived(view.state ? shortPaths(view.state) : []);

  let open = $state.raw<{ path: string; d: DiffResponse } | null>(null);
  async function showDiff(c: Change) {
    const d = await act("Upstream diff", () => client.upstreamDiff(c.source, c.file ?? undefined));
    if (d && client.isShown(d.revision)) open = { path: c.path, d };
  }

  const tone: Record<ChangeKind, string> = { added: "positive", removed: "negative", changed: "accent", pin: "", "no-snapshot": "warning" };
</script>

<section class="report" data-testid="report">
  <div class="summary-row">
    <h3>{report ? report.verb : result.kind}</h3>
    <span class="pill" class:negative={!!result.error} class:positive={!result.error}>{result.error ? "failed" : "done"}</span>
  </div>
  {#if result.error}
    <p class="t error scrollx line-scroll" use:scrollable={"Error"}>{result.error.code}: {result.error.message}</p>
  {/if}
  {#if report}
    {#if report.changes.length > 0}
      <div class="part">
        <h4>Changes</h4>
        <div class="scroll group-card">
          <table class="changes">
            <thead><tr><th>Kind</th><th>Path</th><th>Old</th><th>New</th><th><span class="visually-hidden">Diff</span></th></tr></thead>
            <tbody>
              {#each report.changes as c, i (i)}
                <tr>
                  <td><span class="pill {tone[c.kind]}">{c.kind}</span></td>
                  <td class="t mono path-cell">{c.path}</td>
                  <td class="t mono muted old">{c.old}</td>
                  <td class="t mono new">{c.new}</td>
                  <td class="num act">{#if c.file}<button class="text small" onclick={() => showDiff(c)}>Diff</button>{/if}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>
    {/if}
    {#if report.findings.length > 0}
      <div class="part">
        <h4>Checks</h4>
        <Findings findings={report.findings} {prefixes} />
      </div>
    {/if}
    {#if report.lines.length > 0}
      <div class="part">
        <h4>Output</h4>
        <pre class="lines" use:scrollable={"Output"}>{report.lines.join("\n")}</pre>
      </div>
    {:else if report.changes.length === 0 && report.findings.length === 0 && !result.error}
      <p class="muted">No changes.</p>
    {/if}
  {/if}
</section>

{#if open && open.d.revision === view.shown}
  <Drawer title="Upstream change" path={open.path} onclose={() => (open = null)}>
    <Diff files={open.d.files} from={open.d.old} to={open.d.new} />
  </Drawer>
{/if}

<style>
  .report {
    display: grid;
    gap: 16px;
  }
  .summary-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .summary-row h3 {
    text-transform: capitalize;
  }
  .part {
    display: grid;
    gap: 8px;
  }
  .part h4 {
    margin: 0;
    font-size: var(--fs-small);
    font-weight: 600;
    color: var(--muted);
  }
  .scroll,
  .scrollx {
    overflow-x: auto;
  }
  .lines {
    padding: 12px 14px;
    background: var(--raised);
    border: 1px solid var(--rule);
    border-radius: var(--radius-card);
    line-height: 19px;
    max-height: 420px;
  }
  .changes .path-cell {
    width: 100%;
    max-width: 0;
    overflow-x: auto;
  }
  @media (max-width: 640px) {
    .changes thead {
      display: none;
    }
    .changes,
    .changes tbody {
      display: block;
    }
    .changes tr {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 4px 12px;
      padding: 10px 14px;
      border-bottom: 1px solid var(--rule);
    }
    .changes tr:last-child {
      border-bottom: none;
    }
    .changes td {
      display: block;
      padding: 0;
      border: none;
    }
    .changes .act {
      margin-left: auto;
    }
    .changes .path-cell {
      order: 1;
      flex-basis: 100%;
      overflow-x: auto;
      max-width: 100%;
    }
    .changes .old,
    .changes .new {
      order: 2;
      overflow-x: auto;
      max-width: 100%;
    }
    .changes .old:empty,
    .changes .new:empty {
      display: none;
    }
    .changes .old::before {
      content: "old ";
      color: var(--muted);
    }
    .changes .new::before {
      content: "new ";
      color: var(--muted);
    }
  }
</style>
