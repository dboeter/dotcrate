<script lang="ts">
  import type { Client } from "../api/client";
  import type { Change, DiffResponse, Finished } from "../api/types";
  import Diff from "./Diff.svelte";
  import Drawer from "./Drawer.svelte";
  import Findings from "./Findings.svelte";
  import { verbName } from "./jobs";
  import { act } from "./notice.svelte";
  import { shortPaths } from "./session";
  import type { View } from "./view";

  // What a run or an add did, also when it failed halfway.
  let { result, client, view }: { result: Finished; client: Client; view: View } = $props();
  const report = $derived(result.report);
  const prefixes = $derived(view.state ? shortPaths(view.state) : []);
  const name = $derived(verbName[report?.verb as keyof typeof verbName] ?? (result.kind === "add" ? "Add" : result.kind));

  let open = $state.raw<{ path: string; d: DiffResponse } | null>(null);
  async function showDiff(c: Change) {
    const d = await act("Compare", () => client.upstreamDiff(c.source, c.file ?? undefined));
    if (d && client.isShown(d.revision)) open = { path: c.path, d };
  }

  const kinds: Record<Change["kind"], string> = { added: "New", removed: "Removed", changed: "Changed", pin: "Pin", "no-snapshot": "No earlier copy" };
</script>

<section class="report" data-testid="report">
  <h3>{name} {result.error ? "failed" : "done"}</h3>
  {#if result.error}
    <p class="callout bad t">{result.error.message}</p>
  {/if}
  {#if report}
    {#if report.unrecorded}<p class="callout t">The source history does not hold this run: {report.unrecorded}</p>{/if}
    {#if report.changes.length}
      <div class="part">
        <h3>Changes in the config</h3>
        <ul>
          {#each report.changes as c, i (i)}
            <li>
              <span class="kind">{kinds[c.kind]}</span>
              <span class="mono t">{c.path}{#if c.old || c.new}<span class="steel">{c.old ? ` from ${c.old}` : ""}{c.new ? ` to ${c.new}` : ""}</span>{/if}</span>
              {#if c.file}<button class="plain small" onclick={() => showDiff(c)}>Compare</button>{/if}
            </li>
          {/each}
        </ul>
      </div>
    {/if}
    {#if report.findings.length}
      <div class="part">
        <h3>Checks</h3>
        <Findings findings={report.findings} {prefixes} />
      </div>
    {/if}
    {#if report.lines.length}
      <div class="part">
        <h3>Output</h3>
        <pre>{report.lines.join("\n")}</pre>
      </div>
    {:else if !report.changes.length && !report.findings.length && !result.error}
      <p class="steel">Nothing changed.</p>
    {/if}
  {/if}
</section>

{#if open && open.d.revision === view.shown}
  <Drawer title="Change in the source" path={open.path} onclose={() => (open = null)}>
    <Diff files={open.d.files} from={open.d.old} to={open.d.new} />
  </Drawer>
{/if}

<style>
  .report,
  .part {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
  .report {
    gap: 18px;
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    grid-template-columns: 92px minmax(0, 1fr) auto;
    gap: 12px;
    padding: 5px 0;
  }
  .kind {
    font-size: var(--small);
  }
  pre {
    padding: 12px 14px;
    border-radius: var(--round);
    background: var(--inset);
    line-height: 19px;
  }
</style>
