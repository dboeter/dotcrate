<script lang="ts">
  import { untrack } from "svelte";
  import { scrollable } from "../lib/scrollable";
  import type { Client } from "../api/client";
  import type { DiffResponse, FileResponse, FindingLevel, PlanRecord, RecordKind, Ref, State, Verdict, VerdictCode } from "../api/types";
  import Diff from "../lib/Diff.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import Findings from "../lib/Findings.svelte";
  import { act, say } from "../lib/notice.svelte";
  import Path from "../lib/Path.svelte";
  import { filesIssueCount, pathHas, plural, primaryNeed, shortPaths, unapproved } from "../lib/session";
  import { regainFocus } from "../lib/trap";
  import type { View } from "../lib/view";

  let { client, view, session, oninstall, initialOwner }: { initialOwner: string; client: Client; view: View; session: State; oninstall: () => void } = $props();

  const notOk = $derived(session.status.filter((v) => v.code !== "OK"));
  const idleErrors = $derived(session.findings.filter((f) => f.level === "error" && f.unselected).length);
  const waitingReview = $derived(unapproved(session));
  const checkFindings = $derived(session.findings.filter((f) => !(f.gate === "vetted" && f.level === "warning")));
  const staleOverrides = $derived(session.overrides.filter((o) => !session.components.some((c) => c.key.ref === o.key.ref)));
  const issueCount = $derived(filesIssueCount(session));

  const tabOrder = ["issues", "installed", "plan"] as const;
  type FilesTab = (typeof tabOrder)[number];
  let pickedTab = $state<FilesTab | "">(untrack(() => initialOwner ? "installed" : ""));
  const tab = $derived<FilesTab>(pickedTab || (issueCount > 0 ? "issues" : "installed"));

  function onTabKey(e: KeyboardEvent) {
    const idx = tabOrder.indexOf(tab);
    let next: number;
    if (e.key === "ArrowRight") next = (idx + 1) % tabOrder.length;
    else if (e.key === "ArrowLeft") next = (idx - 1 + tabOrder.length) % tabOrder.length;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = tabOrder.length - 1;
    else return;
    e.preventDefault();
    const target = tabOrder[next];
    if (!target) return;
    pickedTab = target;
    queueMicrotask(() => document.getElementById(`files-tab-${target}`)?.focus());
  }

  const prefixes = $derived(shortPaths(session));

  // Installed files filters
  let query = $state("");
  let owner = $state(untrack(() => initialOwner));
  const owners = $derived([...new Set(session.status.map((v) => v.owner))]);
  const filterFiles = (list: Verdict[]) =>
    list.filter((v) => (!owner || v.owner === owner) && (!query.trim() || pathHas(v.destination.label, query.trim().toLowerCase(), prefixes)));
  const shownIssuesFiles = $derived(filterFiles(notOk));
  const shownAllFiles = $derived(filterFiles(session.status));

  // Findings filters
  let level = $state<FindingLevel | "">("");
  let fq = $state("");
  const shownFindings = $derived(
    checkFindings.filter((f) => {
      if (level && f.level !== level) return false;
      const q = fq.trim().toLowerCase();
      return !q || f.message.toLowerCase().includes(q) || (f.path ? pathHas(f.path.label, q, prefixes) : false) || f.gate.toLowerCase().includes(q);
    }),
  );

  // Plan filters
  let planOwner = $state("");
  let planKind = $state<RecordKind | "">("");
  let pq = $state("");
  const planOwners = $derived([...new Set(session.records.map((r) => r.owner))]);
  const planKinds = $derived([...new Set(session.records.map((r) => r.kind))]);
  const shownRecords = $derived(
    session.records.filter((r) => {
      if (planOwner && r.owner !== planOwner) return false;
      if (planKind && r.kind !== planKind) return false;
      const q = pq.trim().toLowerCase();
      return !q || pathHas(r.destination.label, q, prefixes) || pathHas(r.source.label, q, prefixes) || r.component.toLowerCase().includes(q);
    }),
  );

  // Drawer state
  let open = $state.raw<{
    rev: number;
    title: string;
    path: string;
    dest?: Ref;
    diff?: DiffResponse;
    file?: FileResponse;
    generations?: Ref[];
  } | null>(null);
  const current = $derived(open && open.rev === view.shown ? open : null);

  async function showDiff(dest: Ref) {
    const d = await act("Diff", () => client.diff(dest));
    if (d && client.isShown(d.revision)) open = { rev: d.revision, title: "File diff", path: dest.label, dest, diff: d };
  }

  async function showBackups(dest: Ref) {
    const b = await act("Backups", () => client.backups(dest));
    if (b && client.isShown(b.revision)) open = { rev: b.revision, title: "Backups", path: dest.label, dest, generations: b.generations };
  }

  async function showBackupDiff(dest: Ref, gen: Ref) {
    const d = await act("Backup diff", () => client.backupDiff(dest, gen));
    const generations = open?.rev === d?.revision ? open?.generations : undefined;
    if (d && client.isShown(d.revision)) open = { rev: d.revision, title: `Backup ${gen.label}`, path: dest.label, dest, diff: d, generations };
  }

  async function showSource(r: PlanRecord) {
    const f = await act("Source file", () => client.file(r.source));
    if (f && client.isShown(f.revision)) open = { rev: f.revision, title: "Source file", path: r.source.label, file: f };
  }

  async function adopt(v: Verdict) {
    const r = await act("Adopt", () => client.adopt(v.destination));
    if (r) say(`Adopted into ${r.written}.`);
    regainFocus();
  }

  async function restore(dest: Ref, gen: Ref) {
    const r = await act("Restore", () => client.restore(dest, gen));
    if (r) say(r.changed ? `Restored ${gen.label}.` : `Already matched ${gen.label}.`);
  }

  async function removeOverride(key: Ref) {
    const r = await act("Remove override", () => client.setOverride(key, ""));
    if (r) say(`Removed override ${key.label}.`);
    regainFocus();
  }

  const tone: Record<VerdictCode, string> = { OK: "positive", MISSING: "warning", STALE: "warning", DRIFTED: "negative", INVALID: "negative" };
  const need = $derived(primaryNeed(session));

  const summary = $derived.by(() => {
    switch (need?.kind) {
      case "plan":
        return { text: "Config has an error — no plan could be built.", cls: "error" };
      case "check":
        return { text: `${plural(need.count, "check error")} block${need.count === 1 ? "s" : ""} install.`, cls: "error" };
      case "review":
        return { text: `${plural(need.count, "vendored component")} waiting for review before install.`, cls: "warn" };
      case "drift":
        return { text: `${need.count} of ${plural(session.status.length, "installed file")} differ from your config.`, cls: "" };
    }
    if (idleErrors > 0) return { text: `No blocking errors. ${plural(idleErrors, "error")} in unselected components.`, cls: "" };
    if (session.status.length === 0) return { text: "No files planned yet.", cls: "" };
    return { text: `All ${plural(session.status.length, "installed file")} match your config.`, cls: "" };
  });

  const canInstall = $derived(need?.kind === "drift");
</script>

{#snippet fileTable(list: Verdict[])}
  <div class="group-card">
    <div class="scroll">
      <table class="files">
        <thead><tr><th>Status</th><th>Destination</th><th>Runtime</th><th>Component</th><th class="acts"><span class="visually-hidden">Actions</span></th></tr></thead>
        <tbody>
          {#each list as v, i (i)}
            <tr>
              <td><span class="pill {tone[v.code]}">{v.code}</span></td>
              <td class="dest" tabindex="-1">
                <Path label={v.destination.label} {prefixes} />
                {#if v.key}<div class="sub">key <span class="t mono">{v.key}</span></div>{/if}
                {#if v.reason}<div class="t error sub">{v.reason}</div>{/if}
              </td>
              <td class="t muted">{v.owner}</td>
              <td>{#if v.component}<div class="t">{v.component}</div><div class="t sub">{v.origin}</div>{:else}<span class="muted">–</span>{/if}</td>
              <td class="acts">
                <button class="text small" onclick={() => showDiff(v.destination)}>Diff</button>
                <button class="text small" onclick={() => showBackups(v.destination)}>Backups</button>
                {#if v.code === "DRIFTED" && v.origin === "own"}
                  <button class="small" onclick={() => adopt(v)}>Adopt</button>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
{/snippet}

<div class="page-head">
  <div>
    <h1>Files</h1>
    <p class="subhead {summary.cls}">
      {summary.text}{#if waitingReview > 0 && need?.kind === "review"} <a href="#review">Open review</a>{/if}
    </p>
  </div>
  {#if canInstall}
    <div class="actions">
      <button class="primary" disabled={!!view.job} onclick={oninstall}>Preview install</button>
    </div>
  {/if}
</div>

<div class="tab-row">
  <div class="segmented" role="tablist" aria-label="Files view">
    <button
      id="files-tab-issues"
      role="tab"
      aria-selected={tab === "issues"}
      aria-controls="files-panel"
      tabindex={tab === "issues" ? 0 : -1}
      class:on={tab === "issues"}
      onkeydown={onTabKey}
      onclick={() => (pickedTab = "issues")}
    >
      Issues<span class="seg-count num">{issueCount}</span>
    </button>
    <button
      id="files-tab-installed"
      role="tab"
      aria-selected={tab === "installed"}
      aria-controls="files-panel"
      tabindex={tab === "installed" ? 0 : -1}
      class:on={tab === "installed"}
      onkeydown={onTabKey}
      onclick={() => (pickedTab = "installed")}
    >
      Installed<span class="seg-count num">{session.status.length}</span>
    </button>
    <button
      id="files-tab-plan"
      role="tab"
      aria-selected={tab === "plan"}
      aria-controls="files-panel"
      tabindex={tab === "plan" ? 0 : -1}
      class:on={tab === "plan"}
      onkeydown={onTabKey}
      onclick={() => (pickedTab = "plan")}
    >
      Plan<span class="seg-count num">{session.records.length}</span>
    </button>
  </div>
</div>

<div id="files-panel" role="tabpanel" aria-labelledby={`files-tab-${tab}`}>
{#if tab === "issues"}
  {#if issueCount === 0}
    <div class="group-card">
      <p class="empty">
        No file or check issues.{#if waitingReview > 0} <a href="#review">{plural(waitingReview, "vendored component")} waiting for review</a>.{/if}
        {#if session.status.length > 0}
          <button class="text small" onclick={() => { pickedTab = "installed"; regainFocus(); }}>View installed files</button>
        {/if}
      </p>
    </div>
  {:else}
    <div class="stack">
      {#if session.planError}
        <section class="card compose">
          <h2>Config error</h2>
          <pre class="error t" use:scrollable={"Config error"}>{session.planError}</pre>
        </section>
      {/if}

      {#if staleOverrides.length > 0}
        <section class="part">
          <h2>Stale overrides</h2>
          <div class="group-card">
            <div class="scroll">
              <table>
                <thead><tr><th>Missing component</th><th>Installed name</th><th class="acts"><span class="visually-hidden">Actions</span></th></tr></thead>
                <tbody>
                  {#each staleOverrides as o (o.key.ref)}
                    <tr>
                      <td class="t mono">{o.key.label}</td>
                      <td class="t">{o.installed}</td>
                      <td class="acts"><button class="small" disabled={!!view.job} onclick={() => removeOverride(o.key)}>Remove</button></td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          </div>
        </section>
      {/if}

      {#if checkFindings.length > 0}
        <section class="part">
          <div class="part-head">
            <h2>Checks</h2>
            {#if checkFindings.length > 3}
              <div class="filter-bar inline-filter">
                <input type="search" placeholder="Filter checks…" aria-label="Filter findings" bind:value={fq} />
                <select bind:value={level} aria-label="Level">
                  <option value="">All levels</option>
                  <option value="error">Errors</option>
                  <option value="warning">Warnings</option>
                </select>
              </div>
            {/if}
          </div>
          <Findings findings={shownFindings} {prefixes} empty="No checks match this filter." />
        </section>
      {/if}

      {#if notOk.length > 0}
        <section class="part">
          <div class="part-head">
            <h2>Out-of-sync files</h2>
            <div class="filter-bar inline-filter">
              <input type="search" placeholder="Filter by path…" aria-label="Filter by path" bind:value={query} />
              {#if owners.length > 1}
                <select bind:value={owner} aria-label="Runtime">
                  <option value="">All runtimes</option>
                  {#each owners as o (o)}<option value={o}>{o}</option>{/each}
                </select>
              {/if}
            </div>
          </div>
          {#if shownIssuesFiles.length === 0}
            <div class="group-card"><p class="empty">No files match this filter.</p></div>
          {:else}
            {@render fileTable(shownIssuesFiles)}
          {/if}
        </section>
      {/if}
    </div>
  {/if}
{:else if tab === "installed"}
  {#if session.planError}
    <div class="group-card">
      <p class="empty">Fix the config error first to inspect installed files. <button class="text small" onclick={() => (pickedTab = "issues")}>View error</button></p>
    </div>
  {:else if session.status.length === 0}
    <div class="group-card">
      <p class="empty">No files planned yet. Select components on the <a href="#components">Components</a> screen.</p>
    </div>
  {:else}
    <div class="filter-bar">
      <input type="search" placeholder="Filter by path…" aria-label="Filter by path" bind:value={query} />
      {#if owners.length > 1}
        <select bind:value={owner} aria-label="Runtime">
          <option value="">All runtimes</option>
          {#each owners as o (o)}<option value={o}>{o}</option>{/each}
        </select>
      {/if}
      <span class="grow"></span>
      <span class="muted small num">{shownAllFiles.length === session.status.length ? plural(session.status.length, "file") : `${shownAllFiles.length} of ${plural(session.status.length, "file")}`}</span>
    </div>
    {#if shownAllFiles.length === 0}
      <div class="group-card"><p class="empty">No files match this filter.</p></div>
    {:else}
      {@render fileTable(shownAllFiles)}
    {/if}
  {/if}
{:else}
  {#if session.planError}
    <div class="group-card">
      <p class="empty">Fix the config error first to build a plan. <button class="text small" onclick={() => (pickedTab = "issues")}>View error</button></p>
    </div>
  {:else if session.records.length === 0}
    <div class="group-card"><p class="empty">No records in the plan.</p></div>
  {:else}
    <div class="filter-bar">
      <input type="search" placeholder="Filter by path or component…" aria-label="Filter records" bind:value={pq} />
      <select bind:value={planOwner} aria-label="Owner">
        <option value="">All runtimes</option>
        {#each planOwners as o (o)}<option value={o}>{o}</option>{/each}
      </select>
      <select bind:value={planKind} aria-label="Kind">
        <option value="">All kinds</option>
        {#each planKinds as k (k)}<option value={k}>{k}</option>{/each}
      </select>
      <span class="grow"></span>
      <span class="muted small num">{shownRecords.length === session.records.length ? plural(session.records.length, "record") : `${shownRecords.length} of ${plural(session.records.length, "record")}`}</span>
    </div>
    {#if shownRecords.length === 0}
      <div class="group-card"><p class="empty">No records match this filter.</p></div>
    {:else}
      <div class="group-card">
        <div class="scroll">
          <table class="records">
            <thead><tr><th>Kind</th><th>Runtime</th><th>Component</th><th>Destination and source</th></tr></thead>
            <tbody>
              {#each shownRecords as r, i (i)}
                <tr>
                  <td><span class="pill">{r.kind}</span></td>
                  <td class="t muted">{r.owner}</td>
                  <td class="comp">
                    {#if r.component}<div class="t line">{r.component}</div>{/if}
                    <div class="t line sub">{[r.component ? r.origin : "", r.renderer ? `(${r.renderer})` : ""].filter(Boolean).join(" ")}</div>
                  </td>
                  <td class="paths">
                    <div class="line" tabindex="-1"><button class="link" title="Diff installed file against plan" onclick={() => showDiff(r.destination)}><Path label={r.destination.label} {prefixes} /></button></div>
                    <div class="line src" tabindex="-1">from <button class="link" title="Preview source file" onclick={() => showSource(r)}><Path label={r.source.label} {prefixes} /></button></div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>
    {/if}
  {/if}
{/if}
</div>

{#if current}
  <Drawer title={current.title} path={current.path} onclose={() => (open = null)}>
    {#if current.generations && current.dest}
      {#if current.generations.length === 0}
        <p class="empty">No backups for this file.</p>
      {:else}
        {@const dest = current.dest}
        <p class="muted">
          Restoring writes this one file back. Its source and pin stay, so the file then differs from the plan and the next install replaces it.
          To go back to an earlier version of a vendored source, use <strong>History</strong> in <a href="#sources" onclick={() => (open = null)}>Sources</a>.
        </p>
        <div class="group-card">
          <table>
            <thead><tr><th>Backup generation</th><th class="acts"><span class="visually-hidden">Actions</span></th></tr></thead>
            <tbody>
              {#each current.generations as g (g.ref)}
                <tr>
                  <td class="t mono">{g.label}</td>
                  <td class="acts">
                    <button class="text small" onclick={() => showBackupDiff(dest, g)}>Diff</button>
                    <button class="small" onclick={() => restore(dest, g)}>Restore</button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    {/if}
    {#if current.diff}
      <Diff files={current.diff.files} from={current.diff.old} to={current.diff.new} />
    {:else if current.file}
      <pre class="box">{current.file.content}</pre>
    {/if}
  </Drawer>
{/if}

<style>
  .tab-row {
    margin-bottom: 16px;
  }
  .stack {
    display: grid;
    gap: 20px;
  }
  .part {
    display: grid;
    gap: 10px;
  }
  .part-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }
  .inline-filter {
    margin-bottom: 0;
  }
  .compose {
    display: grid;
    gap: 8px;
  }
  .compose pre {
    padding: 4px 12px 6px 0;
    scrollbar-width: thin;
  }
  .scroll {
    overflow-x: auto;
  }
  .sub {
    font-size: 11.5px;
    color: var(--subtle);
    margin-top: 2px;
  }
  .small {
    font-size: var(--fs-small);
  }
  .files td.dest {
    width: 100%;
    max-width: 0;
    overflow-x: auto;
  }
  .acts {
    text-align: right;
    white-space: nowrap;
  }
  .paths {
    width: 100%;
    max-width: 0;
  }
  .comp {
    max-width: 240px;
  }
  .comp .line {
    overflow-x: auto;
  }
  .paths .line {
    overflow-x: auto;
    white-space: nowrap;
    scrollbar-width: thin;
  }
  .paths .line :focus-visible {
    outline-offset: -2px;
  }
  .paths .src {
    margin-top: 2px;
    font-size: 11.5px;
    color: var(--subtle);
  }
  .link {
    height: auto;
    padding: 0;
    border: none;
    background: none;
    box-shadow: none;
    text-align: left;
  }
  .link:hover:not(:disabled) {
    background: none;
    text-decoration: underline;
    text-decoration-color: var(--accent);
  }
  .box {
    line-height: 19px;
  }

  @media (max-width: 960px) {
    .files thead,
    .records thead {
      display: none;
    }
    .files,
    .files tbody,
    .records,
    .records tbody {
      display: block;
    }
    .files tr,
    .records tr {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 6px 12px;
      padding: 12px 14px;
      border-bottom: 1px solid var(--rule);
    }
    .files tr:last-child,
    .records tr:last-child {
      border-bottom: none;
    }
    .files td,
    .records td {
      display: block;
      padding: 0;
      border: none;
    }
    .files td.dest,
    .records .paths {
      order: 1;
      flex-basis: 100%;
      max-width: 100%;
    }
    .records .comp {
      max-width: 100%;
    }
    .files .acts {
      order: 2;
      text-align: left;
    }
    .files .acts button.text:first-child {
      margin-left: -6px;
    }
  }
  @media (max-width: 640px) {
    .filter-bar input[type="search"] {
      width: 100%;
    }
  }
</style>
