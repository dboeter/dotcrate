<script lang="ts">
  import { onMount } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import type { Client } from "../api/client";
  import type { Review, State, Update, UpdateComponent } from "../api/types";
  import Diff from "../lib/Diff.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import Findings from "../lib/Findings.svelte";
  import { samePins } from "../lib/history";
  import { act, say } from "../lib/notice.svelte";
  import { fullPaths } from "../lib/session";
  import type { View } from "../lib/view";

  let { client, view, session, update, componentId, onclose, onreport }: {
    client: Client; view: View; session: State; update: Update; componentId?: string; onclose: () => void; onreport: () => void;
  } = $props();

  let review = $state.raw<Review | null>(null);
  let selected = $state("");
  let loading = $state(false);
  let current = $state(false);
  let note = $state("");
  const component = $derived(update.components.find(c => c.id === selected));
  const next = $derived(update.components.find(c => c.approval === "needs-review"));
  const busy = $derived(loading || !!view.job || view.startingJob);
  const files = $derived(review ? current ? review.current : review.files : []);
  const collapsed = $derived(new SvelteSet(files.map(f => f.path)));

  async function inspect(c: UpdateComponent) {
    loading = true;
    current = false;
    selected = c.id;
    review = null;
    const result = await act("Review update", () => client.reviewUpdate(update.id, c));
    if (result && client.isShown(result.revision) && result.review.update === update.id) review = result.review;
    loading = false;
  }

  onMount(() => {
    const initial = update.components.find(c => c.id === componentId);
    if (initial && initial.change !== "removed" && !update.stale) void inspect(initial);
  });

  async function mark(id: string) {
    loading = true;
    if (await act("Mark reviewed", () => client.markReviewed(id))) {
      review = null;
      say("Review saved for this session. Update the source to apply it.");
    }
    loading = false;
  }

  function blockerLink(reason: string): { href: string; label: string } | null {
    if (reason.includes("overrides it")) return { href: "#components", label: "Edit override" };
    if (reason.includes("list names it")) return { href: "#components", label: "Edit selection" };
    if (reason.includes("name collision")) return { href: "#components", label: "Resolve in Components" };
    return null;
  }

  const samePin = $derived(samePins(update.currentPins, update.proposedPins));

  async function postpone() {
    if (await act("Postpone update", () => client.postponeUpdate(update.id, note.trim()))) {
      onclose();
      say("Update postponed. Your config is unchanged.", false, { label: "View sources", run: () => { location.hash = "#sources"; } });
    }
  }

  async function apply() {
    await act("Update source", async () => {
      const before = client.finished.run;
      const returning = update.returning;
      const reason = note.trim();
      await client.applyUpdate(update.id, reason);
      const result = client.finished.run;
      if (result === before) return;
      // the reason is the person's own text: hand it back when it was not kept
      const missing = result?.report?.unrecorded
        ? ` The source history could not record this${reason ? ` or your reason: “${reason}”` : ""}.`
        : "";
      if (result?.error) {
        if (result.report) {
          say(result.error.message + missing, true, { label: "View report", run: onreport });
          onreport();
        } else {
          say(result.error.message, true);
        }
      } else if (result?.report?.verb === "apply-update") {
        onclose();
        location.hash = "#components";
        const done = returning ? "Source returned to the earlier revision. Runtime files are unchanged." : "Source updated. Runtime files are unchanged.";
        say(done + missing, !!missing, missing ? { label: "View report", run: onreport } : null);
      }
    });
  }
</script>

<Drawer title={update.returning ? "Return to an earlier revision" : "Update source"} path={update.source.label} {onclose}>
  <p>These changes share a source pin and apply together. Installation is a separate step.</p>
  {#if update.returning}
    <p>DotCrate fetched the exact commit this source had before. Files you approved then need no new review while their approval is on record. The ref stays {update.gitRef}, so the next check offers what it names.</p>
  {/if}
  {#each update.proposedPins as pin (pin.path)}
    <p class="mono t line-scroll">{pin.path} · {update.currentPins.find(p => p.path === pin.path)?.sha || "Unpinned"} → {pin.sha}</p>
  {/each}
  {#if update.pinOnly}<p>Only the pin changes.</p>{/if}
  {#each update.components as c (c.id)}
    <div class="change">
      <div>
        <strong class="t">{c.key.label}</strong> · {c.type} · {c.change}
        <p class="muted">{c.destinations.join(", ") || "Not selected"} · {c.approval.replaceAll("-", " ")}</p>
      </div>
      {#if c.change !== "removed"}
        <button disabled={busy || update.stale} onclick={() => inspect(c)}>Review update</button>
      {/if}
    </div>
  {/each}
  {#if update.stale}
    <p class="error">This check expired. <a href="#sources" onclick={onclose}>Check for updates again</a>.</p>
  {/if}
  {#each update.blockers as reason, i (i)}
    {@const link = blockerLink(reason)}
    <p class="warning line-scroll">
      <span class="t">{reason}</span>{#if link} <a href={link.href} onclick={onclose}>{link.label}</a>{/if}
    </p>
  {/each}
  {#if loading}<p role="status">Loading…</p>{/if}
  {#if review && component}
    {@const r = review}
    <section>
      <h3 class="t line-scroll">{r.key.label}</h3>
      {#if r.refused}<p class="error t line-scroll">{r.refused}</p>{/if}
      <p class="mono t line-scroll">{r.currentPin || "Unpinned"} → {r.proposedPin}</p>
      <p>{r.destinations.join(", ") || "Not selected"}</p>
      <Findings findings={r.findings} prefixes={fullPaths(session)} />
      {#if r.current.length}
        <label><input type="checkbox" bind:checked={current} /> Compare with current files</label>
      {/if}
      <p class="t line-scroll">{current ? "Changes from current files" : r.baseLabel || "No approved base. All files are shown."}</p>
      <Diff {files} {collapsed} />
      {#if r.digest}<p class="mono t line-scroll">SHA-256 {r.digest}</p>{/if}
      {#if r.id && !r.refused && component.approval === "needs-review"}
        <button class="primary" disabled={busy || update.stale} onclick={() => mark(r.id)}>Mark reviewed</button>
      {/if}
    </section>
  {:else if next}
    <button disabled={busy || update.stale} onclick={() => inspect(next)}>Review next</button>
  {/if}
  <label class="field">Reason (optional, kept in the source history on this machine)
    <textarea rows="2" maxlength="500" bind:value={note}></textarea>
  </label>
  <div class="actions">
    <button disabled={busy} onclick={() => act("Discard update", () => client.discardUpdate(update.id))}>Discard update</button>
    {#if !samePin && !update.returning}<button disabled={busy || update.stale} onclick={postpone}>Postpone</button>{/if}
    <button class="primary" disabled={busy || !update.ready || update.stale || !!session.dirty.length} onclick={apply}>{update.returning ? "Return to this revision" : "Update source"}</button>
  </div>
</Drawer>

<style>
  .change, .actions { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; padding: 14px 0; border-top: 1px solid var(--rule); }
  .change div { overflow: auto; }
  p { margin: 6px 0 12px; }
  section, .actions { margin-top: 18px; }
</style>
