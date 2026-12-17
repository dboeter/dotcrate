<script lang="ts">
  import { scrollable } from "../lib/scrollable";
  import type { Client } from "../api/client";
  import type { Review, State } from "../api/types";
  import Diff from "../lib/Diff.svelte";
  import Findings from "../lib/Findings.svelte";
  import { act, say } from "../lib/notice.svelte";
  import { regainFocus } from "../lib/trap";
  import { fullPaths, primaryNeed, unapproved } from "../lib/session";
  import type { View } from "../lib/view";
  import { SvelteSet } from "svelte/reactivity";

  let { client, view, session, oninstall, reviewId }: { reviewId: string; client: Client; view: View; session: State; oninstall: () => void } = $props();

  const component = $derived(session.components.find(c => c.id === reviewId));
  const result = $derived(view.finished.vet);
  const all = $derived(result?.vet?.reviews.filter(r => r.key.ref === component?.key.ref && r.type === component.type) ?? []);
  const approved = (r: Review) => !r.refused && (r.approved || view.reviews.get(r.id) === "approved");
  const reviews = $derived(all.filter((r) => !approved(r)));
  const pendingCount = $derived(unapproved(session));
  const vetting = $derived(view.job?.info?.kind === "vet" || view.startingJob);
  const prefixes = $derived(fullPaths(session));

  function recheck() {
    if (component) void act("Review", () => client.vet(component.key));
  }

  // Every diff starts collapsed; per-review set tracks collapsed paths.
  const sets: Record<string, SvelteSet<string>> = {};
  const idOf = (r: Review, i: number) => r.id || r.key.ref + i;
  const collapsed = (r: Review, i: number): SvelteSet<string> => (sets[idOf(r, i)] ??= new SvelteSet(r.files.map((f) => f.path)));
  const collapsible = $derived(reviews.some((r) => r.files.some((f) => f.lines.length > 0)));
  const allCollapsed = $derived(reviews.every((r, i) => r.files.every((f) => f.lines.length === 0 || collapsed(r, i).has(f.path))));

  function toggleAll() {
    const shut = !allCollapsed;
    reviews.forEach((r, i) => {
      const set = collapsed(r, i);
      for (const f of r.files) {
        if (shut) set.add(f.path);
        else set.delete(f.path);
      }
    });
  }

  async function approve(r: Review) {
    const ok = await act(`Approve ${r.key.label}`, () => client.approve(r.id));
    if (ok) say(`Approved ${r.key.label}.`);
    regainFocus();
  }

  const canInstallNow = $derived(primaryNeed(session)?.kind === "drift");
</script>

<div class="page-head">
  <p class="subhead">Selected by {Object.entries(component?.runtimes ?? {}).filter(([, state]) => state === "included").map(([name]) => name).join(", ") || "no runtimes"}</p>
  <div class="actions">
    {#if collapsible}
      <button onclick={toggleAll}>{allCollapsed ? "Expand all" : "Collapse all"}</button>
    {/if}
    <button disabled={!!view.job || view.startingJob || !component || !pendingCount} onclick={recheck}>Re-check</button>
  </div>
</div>

{#if vetting}
  <div class="group-card">
    <p class="empty">Hashing selected vendored components…</p>
  </div>
{:else if result?.error}
  <div class="card">
    <p class="error t line-scroll" use:scrollable={"Error"}>{result.error.code}: {result.error.message}</p>
  </div>
{:else if reviews.length === 0}
  <div class="group-card done-card">
    {#if !all.length && pendingCount > 0}
      <p class="empty">
        Review unavailable.
        <button class="text small" disabled={!!view.job || view.startingJob} onclick={recheck}>Load review</button>
      </p>
    {:else if result && all.length > 0}
      <p class="empty">
        Component approved.
        {#if canInstallNow}
          <span class="cta"><button class="primary small" disabled={!!view.job} onclick={oninstall}>Preview install</button></span>
        {/if}
      </p>
    {:else}
      <p class="empty">Nothing waiting for approval.</p>
    {/if}
  </div>
{/if}

{#each reviews as r, i (idOf(r, i))}
  {@const used = view.reviews.get(r.id)}
  <section class="review card" data-testid="review">
    <div class="head">
      <h2><span class="t">{r.key.label}</span></h2>
      <span class="muted">{r.type} · <span class="t">{r.source}</span></span>
      {#if r.refused}<span class="pill negative">refused</span>{/if}
    </div>

    {#if r.refused}
      <p class="error refusal line-scroll" use:scrollable={"Refusal"}>Cannot be approved: <span class="t">{r.refused}</span></p>
    {/if}

    {#if r.base}
      <p class="muted meta">Changes since approved snapshot <span class="t mono">{r.base}</span>.</p>
    {:else if !r.refused || r.files.length > 0}
      <p class="muted meta">No previous approval — every file is shown.</p>
    {/if}

    {#if r.findings.length > 0}
      <div class="part">
        <h3>Checks</h3>
        <Findings findings={r.findings} {prefixes} />
      </div>
    {/if}

    {#if !r.refused || r.files.length > 0}
      <div class="part">
        <h3>Files</h3>
        <Diff files={r.files} collapsed={collapsed(r, i)} />
      </div>
    {/if}

    {#if r.digest}
      <p class="mono digest" use:scrollable={"Digest"}>SHA-256 <span class="t">{r.digest}</span></p>
    {/if}

    {#if used === "gone" || (r.id && !r.refused)}
      <div class="end">
        {#if used === "gone"}
          <p class="warning">This review expired or was already approved. Click Re-check to reload.</p>
        {:else if r.id && !r.refused}
          <button class="primary" disabled={!!view.job} onclick={() => approve(r)}>Approve <span class="t">{r.key.label}</span></button>
        {/if}
      </div>
    {/if}
  </section>
{/each}

<style>
  .done-card .cta {
    display: inline-block;
    margin-left: 10px;
  }
  .review {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
  }
  .review + .review {
    margin-top: 18px;
  }
  .head {
    display: flex;
    align-items: baseline;
    gap: 10px;
    flex-wrap: wrap;
  }
  .meta {
    font-size: 13px;
  }
  .part {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
  .digest {
    color: var(--subtle);
    font-size: 12px;
    overflow-x: auto;
    white-space: nowrap;
    padding: 2px 8px 2px 6px;
    margin-left: -6px;
    scrollbar-width: thin;
  }
  .end {
    overflow-x: auto;
    padding-top: 14px;
    border-top: 1px solid var(--rule);
  }
</style>
