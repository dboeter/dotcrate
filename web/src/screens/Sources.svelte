<script lang="ts">
  import { escape } from "../lib/escape";
  import { scrollable } from "../lib/scrollable";
  import type { Client } from "../api/client";
  import type { AddLine, Candidate, DiffResponse, HistoryResponse, Source, State } from "../api/types";
  import { checkUpdates } from "../lib/updates";
  import HistoryPanel from "./HistoryPanel.svelte";
  import SourceUpdates from "./SourceUpdates.svelte";
  import UpdatePanel from "./UpdatePanel.svelte";
  import Diff from "../lib/Diff.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import Icon from "../lib/Icon.svelte";
  import { act, say } from "../lib/notice.svelte";
  import Report from "../lib/Report.svelte";
  import { plural, unapproved } from "../lib/session";
  import type { View } from "../lib/view";

  let { client, view, session, onreport }: { client: Client; view: View; session: State; onreport: () => void } = $props();

  // --- Add / Browse panel ---
  let url = $state("");
  let gitRef = $state("");
  let addOpen = $state(false);
  let dismissedBrowse = $state("");
  let dismissedAddRev = $state(0);

  const browse = $derived(view.finished.browse?.browse ?? null);
  const browseError = $derived(view.finished.browse?.error ?? null);
  const browseToken = $derived(browse?.id ?? (browseError ? `${browseError.code}:${browseError.message}` : ""));
  const browsing = $derived(view.job?.info?.kind === "browse");
  const showAdd = $derived(addOpen || browsing || (!!browseToken && browseToken !== dismissedBrowse));
  const showAddReport = $derived(!!view.finished.add && !view.job && view.finished.add.revision !== dismissedAddRev);

  let forId = $state("");
  let picked = $state<string[]>([]);
  let sourceName = $state("");
  let asked = $state.raw<{ inputs: string; lines: AddLine[]; error: string } | null>(null);
  let shownPreview = $state("");
  const shownCandidate = $derived(browse?.candidates.find((c) => c.path.ref === shownPreview) ?? null);

  $effect(() => {
    const id = browse?.id ?? "";
    if (id !== forId) {
      forId = id;
      picked = [];
      sourceName = "";
      asked = null;
      shownPreview = "";
    }
  });

  const pickable = (c: Candidate) => !c.problem && !c.vendored;
  const paths = $derived(browse ? browse.candidates.filter((c) => picked.includes(c.path.ref)).map((c) => c.path) : []);
  const inputsKey = $derived(JSON.stringify([browse?.id ?? "", sourceName.trim(), picked]));
  const plan = $derived(asked && asked.inputs === inputsKey ? asked : null);

  // Automatically preview what an add will do whenever picks or source name change.
  $effect(() => {
    const b = browse;
    const key = inputsKey;
    const currentPaths = paths;
    const n = sourceName.trim();
    if (!b || currentPaths.length === 0 || view.job) {
      return;
    }
    if (asked && asked.inputs === key) return;
    let cancelled = false;
    const timer = setTimeout(() => {
      void client
        .planAdd(b.id, n, currentPaths)
        .then((r) => {
          if (!cancelled) asked = { inputs: key, lines: r.lines, error: "" };
        })
        .catch((err) => {
          if (!cancelled) asked = { inputs: key, lines: [], error: err instanceof Error ? err.message : String(err) };
        });
    }, 120);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  });

  function openAddPanel() {
    dismissedBrowse = "";
    addOpen = true;
  }

  function closeAddPanel() {
    addOpen = false;
    dismissedBrowse = browseToken;
  }

  function pick(c: Candidate, on: boolean) {
    picked = on ? [...picked, c.path.ref] : picked.filter((p) => p !== c.path.ref);
  }

  async function addSelected() {
    if (!browse || paths.length === 0) return;
    let failed = false;
    await act("Add", () => client.add(browse.id, sourceName.trim(), paths), undefined, () => (failed = true));
    if (!failed && !client.finished.add?.error) {
      addOpen = false;
      dismissedBrowse = "";
      dismissedAddRev = 0;
      const pending = client.state ? unapproved(client.state) : 0;
      say(
        pending > 0 ? `Added. ${plural(pending, "component")} ready for review.` : "Added.",
        false,
        pending > 0 ? { label: "Review", run: () => (location.hash = "#review") } : null,
      );
    }
  }

  // --- Existing sources ---
  let editing = $state("");
  let typed = $state("");
  let pathsOpen = $state<string[]>([]);
  const togglePaths = (ref: string) => (pathsOpen = pathsOpen.includes(ref) ? pathsOpen.filter((r) => r !== ref) : [...pathsOpen, ref]);
  let diff = $state.raw<{ title: string; d: DiffResponse } | null>(null);

  function focusOnShow(node: HTMLElement) {
    node.focus();
  }

  function startEdit(src: Source) {
    editing = src.name.ref;
    typed = src.gitRef;
  }

  function stopEdit(src: Source) {
    editing = "";
    queueMicrotask(() => document.querySelector<HTMLElement>(`button[data-change="${CSS.escape(src.name.ref)}"]`)?.focus());
  }

  async function setRef(src: Source) {
    const r = typed.trim();
    if (!r) return;
    const ok = await act("Update ref", () => client.setRef(src.name, r));
    if (ok) {
      stopEdit(src);
      say(`Ref for ${src.name.label} set to ${r}. Check for updates to preview changes.`, false, {
        label: `Check ${src.name.label}`,
        run: () => void checkUpdates(client, src),
      });
    }
  }

  let inspecting = $state("");
  let inspectComponent = $state("");
  const update = $derived(session.updates.find(u => u.id && u.id === inspecting));

  function browseSource(src: Source) {
    dismissedBrowse = "";
    addOpen = true;
    void act("Browse", () => client.browse({ source: src.name }));
  }

  async function upstreamDiff(src: Source) {
    const d = await act("Upstream diff", () => client.upstreamDiff(src.name));
    if (d && client.isShown(d.revision)) diff = { title: `Last change · ${src.name.label}`, d };
  }

  let history = $state.raw<HistoryResponse | null>(null);
  async function showHistory(src: Source) {
    const h = await act("Source history", () => client.history(src.name));
    if (h && client.isShown(h.revision)) history = h;
  }

  const componentsOf = (src: Source) => session.components.filter((c) => c.origin === src.name.label).length;
</script>

<div class="page-head">
  <div>
    <h1>Sources</h1>
    <p class="subhead">Pinned repositories vendored into <code>upstream/</code>.</p>
  </div>
  <div class="actions">
    {#if session.sources.length > 0}
      <button disabled={!!view.job || !!session.dirty.length} onclick={() => checkUpdates(client)}>Check for updates</button>
    {/if}
    {#if !showAdd}
      <button class="primary" disabled={!!view.job} onclick={openAddPanel}>
        <Icon name="plus" /><span>Add repository</span>
      </button>
    {/if}
  </div>
</div>

<SourceUpdates {client} {view} {session} onopen={(id, component) => { inspectComponent = component; inspecting = id; }} />
{#if update}
  <UpdatePanel {client} {view} {session} {update} componentId={inspectComponent} {onreport} onclose={() => { inspecting = ""; inspectComponent = ""; }} />
{/if}

{#if showAdd}
  <section class="card add-panel" aria-labelledby="add-heading">
    <div class="add-head">
      <h2 id="add-heading">Add from a repository</h2>
      {#if !browsing}
        <button class="text small" onclick={closeAddPanel} aria-label="Close add panel"><Icon name="close" /></button>
      {/if}
    </div>

    <form
      class="browse-form"
      onsubmit={(e) => {
        e.preventDefault();
        dismissedBrowse = "";
        void act("Browse", () => client.browse({ url: url.trim(), gitRef: gitRef.trim() }));
      }}
    >
      <label class="field">Git URL <input type="text" bind:value={url} placeholder="https://github.com/owner/repo" /></label>
      <label class="field">Ref <input type="text" bind:value={gitRef} placeholder="default branch" /></label>
      <button type="submit" class:primary={!browse} disabled={!url.trim() || !!view.job}>Browse</button>
    </form>

    {#if browsing}
      <p class="muted status-msg">Browsing repository…</p>
    {:else if browseError}
      <p class="error t status-msg line-scroll" use:scrollable={"Error"}>{browseError.code}: {browseError.message}</p>
    {:else if browse}
      <div class="candidates">
        <div class="cand-meta">
          <span class="mono t">{browse.url}</span>
          <span class="muted">at <span class="t mono">{browse.gitRef}</span> (<span class="t mono">{browse.commit.slice(0, 10)}</span>)</span>
          {#if browse.source}<span class="muted">· source <span class="t">{browse.source}</span></span>{/if}
        </div>
        {#if browse.vendored.length > 0}
          <p class="muted small">Already vendored by: <span class="t">{browse.vendored.join(", ")}</span></p>
        {/if}

        {#if browse.candidates.length === 0}
          <p class="empty">No components found in this repository.</p>
        {:else}
          <div class="scroll group-card" use:scrollable={"Candidates"}>
            <table>
              <thead><tr><th><span class="visually-hidden">Pick</span></th><th>Component</th><th>Type</th><th>Description</th><th>Path</th></tr></thead>
              <tbody>
                {#each browse.candidates as c (c.path.ref)}
                  <tr class:off={!pickable(c)}>
                    <td class="pick">
                      <input
                        type="checkbox"
                        aria-label={`pick ${c.path.label}`}
                        disabled={!pickable(c)}
                        checked={picked.includes(c.path.ref)}
                        onchange={(e) => pick(c, e.currentTarget.checked)}
                      />
                    </td>
                    <td class="t name">{c.name}</td>
                    <td class="muted">{c.type}</td>
                    <td class="desc">
                      <div class="t">{c.description}</div>
                      {#if c.problem}<div class="t error small">{c.problem}</div>{/if}
                      {#if c.vendored}<div class="muted small">Already in upstream/<span class="t">{c.vendored}</span></div>{/if}
                      <button class="text small toggle" onclick={() => (shownPreview = c.path.ref)}>Preview</button>
                    </td>
                    <td class="t mono muted">{c.path.label}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>

          {#if plan && plan.lines.length > 0}
            <ul class="plan-lines" data-testid="plan">
              {#each plan.lines as l, i (i)}
                <li>
                  <span class="t mono">{l.path}</span>
                  <span class="muted">{l.extends ? "extends" : "creates"} <span class="t">{l.source}</span></span>
                </li>
              {/each}
            </ul>
          {/if}

          <div class="add-footer">
            <label class="field src-name">Source name <input type="text" bind:value={sourceName} placeholder={browse.name} /></label>
            <div class="add-confirm">
              {#if plan?.error}
                <span class="error small t">{plan.error}</span>
              {:else if paths.length > 0 && !plan}
                <span class="muted small">Checking…</span>
              {:else if plan && plan.lines.length === 0}
                <span class="muted small">Nothing to add.</span>
              {/if}
              <button class="primary" disabled={paths.length === 0 || !!view.job || !plan || !!plan.error || plan.lines.length === 0} onclick={addSelected}>
                {paths.length === 0 ? "Add selected" : `Add ${plural(paths.length, "component")}`}
              </button>
            </div>
          </div>
        {/if}
      </div>
    {/if}
  </section>
{/if}

{#if showAddReport && view.finished.add}
  {@const addResult = view.finished.add}
  <div class="card add-report">
    <div class="add-head">
      <span class="muted small">Add result</span>
      <button class="text small" aria-label="Dismiss add report" onclick={() => (dismissedAddRev = addResult.revision)}>
        <Icon name="close" />
      </button>
    </div>
    <Report result={addResult} {client} {view} />
    {#if unapproved(session) > 0}
      <div class="review-cta">
        <a class="button-link warn" href="#review">Review {plural(unapproved(session), "new component")}</a>
      </div>
    {/if}
  </div>
{/if}

{#if session.sources.length === 0}
  {#if !showAdd}
    <div class="group-card">
      <p class="empty">No external sources yet. Add a git repository to borrow skills, agents, or hooks.</p>
    </div>
  {/if}
{:else}
  <div class="group-card">
    <div class="scroll">
      <table class="sources">
        <thead>
          <tr><th>Source</th><th class="num">Components</th><th>Ref</th><th>Pin</th><th>Paths</th><th class="acts"><span class="visually-hidden">Actions</span></th></tr>
        </thead>
        <tbody>
          {#each session.sources as src (src.name.ref)}
            <tr>
              <td class="name-cell">
                <div class="t name">{src.name.label}</div>
                <div class="t mono url">{src.url}</div>
                {#if pathsOpen.includes(src.name.ref) && src.includePaths.length > 0}
                  <div class="paths-box"><span class="t mono" use:scrollable={`Paths of ${src.name.label}`}>{src.includePaths.join("\n")}</span></div>
                {/if}
              </td>
              <td class="num muted count-cell">{componentsOf(src)}<span class="unit">{componentsOf(src) === 1 ? " component" : " components"}</span></td>
              <td class="ref">
                {#if editing === src.name.ref}
                  <form
                    class="row"
                    use:escape={() => stopEdit(src)}
                    onsubmit={(e) => {
                      e.preventDefault();
                      void setRef(src);
                    }}
                  >
                    <input type="text" size="12" aria-label={`git ref of ${src.name.label}`} bind:value={typed} use:focusOnShow />
                    <button class="small primary" type="submit" disabled={!typed.trim() || !!view.job}>Set</button>
                    <button class="text small" type="button" onclick={() => stopEdit(src)}>Cancel</button>
                  </form>
                {:else}
                  <span class="t mono">{src.gitRef}</span>
                  <button class="text small" data-change={src.name.ref} disabled={!!view.job} onclick={() => startEdit(src)}>Change</button>
                {/if}
              </td>
              <td class="mono pin">
                {#if src.pin}<span title={src.pin}>{src.pin.slice(0, 10)}</span>{:else}<span class="warning">unpinned</span>{/if}
              </td>
              <td class="takes">
                {#if src.includePaths.length === 0}
                  <span class="muted">all</span>
                {:else}
                  <button class="text small" aria-expanded={pathsOpen.includes(src.name.ref)} onclick={() => togglePaths(src.name.ref)}>
                    {pathsOpen.includes(src.name.ref) ? "Hide" : plural(src.includePaths.length, "path")}
                  </button>
                {/if}
              </td>
              <td class="acts">
                <button class="text small" onclick={() => upstreamDiff(src)}>Last change</button>
                <button class="text small" aria-label={`History of ${src.name.label}`} disabled={!!view.job} onclick={() => showHistory(src)}>History</button>
                <button class="small" disabled={!!view.job} onclick={() => browseSource(src)}>Browse</button>
                <button class="small" aria-label={`Check ${src.name.label}`} disabled={!!view.job || !!session.dirty.length} onclick={() => checkUpdates(client, src)}>Check</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
{/if}

{#if diff && diff.d.revision === view.shown}
  <Drawer title={diff.title} onclose={() => (diff = null)}>
    <Diff files={diff.d.files} from={diff.d.old} to={diff.d.new} />
  </Drawer>
{/if}

{#if history && history.revision === view.shown}
  <HistoryPanel {client} {view} {session} {history} onopen={(id) => { inspectComponent = ""; inspecting = id; }} onclose={() => (history = null)} />
{/if}

{#if shownCandidate}
  <Drawer title="Preview" path={shownCandidate.path.label} onclose={() => (shownPreview = "")}>
    <pre class="preview">{shownCandidate.preview}</pre>
  </Drawer>
{/if}

<style>
  .add-panel {
    margin-bottom: 18px;
    display: grid;
    gap: 14px;
  }
  .add-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .browse-form {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 180px auto;
    gap: 10px;
    align-items: end;
  }
  .browse-form input {
    width: 100%;
  }
  .status-msg {
    font-size: 13px;
  }
  .candidates {
    display: grid;
    gap: 10px;
    padding-top: 12px;
    border-top: 1px solid var(--rule);
  }
  .cand-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    font-size: var(--fs-small);
    align-items: baseline;
  }
  .pick {
    width: 34px;
  }
  .desc {
    max-width: 440px;
  }
  .desc > .t {
    overflow-x: auto;
  }
  .off .name {
    color: var(--subtle);
  }
  .toggle {
    margin-left: -6px;
    margin-top: 2px;
  }
  .plan-lines {
    list-style: none;
    margin: 0;
    padding: 8px 12px;
    background: var(--raised);
    border: 1px solid var(--rule);
    border-radius: 8px;
    display: grid;
    gap: 4px;
    font-size: var(--fs-small);
  }
  .plan-lines li {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 4px 12px;
    overflow-x: auto;
  }
  .add-footer {
    display: flex;
    align-items: flex-end;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
    padding-top: 4px;
  }
  .src-name {
    min-width: 200px;
  }
  .add-confirm {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
    margin-left: auto;
  }
  .add-report {
    margin-bottom: 18px;
    display: grid;
    gap: 12px;
  }
  .review-cta {
    display: flex;
    justify-content: flex-end;
  }

  .scroll {
    overflow-x: auto;
  }
  .name-cell {
    max-width: 360px;
  }
  .name {
    font-weight: 500;
  }
  .url {
    font-size: 11.5px;
    color: var(--subtle);
    margin-top: 2px;
    overflow-x: auto;
  }
  .paths-box {
    margin-top: 6px;
    padding: 6px 8px;
    background: var(--raised);
    border-radius: 6px;
    font-size: 11.5px;
    overflow-x: auto;
  }
  .ref,
  .pin,
  .takes,
  .count-cell {
    white-space: nowrap;
  }
  .unit {
    display: none;
  }
  .acts {
    text-align: right;
    white-space: nowrap;
  }
  .small {
    font-size: var(--fs-small);
  }
  .preview {
    font-size: 12.5px;
    line-height: 19px;
  }

  @media (max-width: 960px) {
    .sources thead {
      display: none;
    }
    .sources,
    .sources tbody {
      display: block;
    }
    .sources tr {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 6px 12px;
      padding: 12px 14px;
      border-bottom: 1px solid var(--rule);
    }
    .sources tr:last-child {
      border-bottom: none;
    }
    .sources td {
      display: block;
      padding: 0;
      border: none;
    }
    .sources td.name-cell {
      flex-basis: 100%;
      max-width: 100%;
    }
    .sources .unit {
      display: inline;
    }
    .sources .acts {
      flex-basis: 100%;
      text-align: left;
      margin-top: 4px;
    }
    .sources .acts button.text:first-child {
      margin-left: -6px;
    }
  }
  @media (max-width: 640px) {
    .browse-form {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
