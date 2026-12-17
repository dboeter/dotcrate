<script lang="ts">
  import { untrack } from "svelte";
  import type { Client } from "../api/client";
  import type { Component, ComponentType, DiffResponse, FileResponse, PlanRecord, Runtime, SearchMatch, State } from "../api/types";
  import { checkUpdates } from "../lib/updates";
  import UpdatePanel from "./UpdatePanel.svelte";
  import Review from "./Review.svelte";
  import Diff from "../lib/Diff.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import FileAtLine from "../lib/FileAtLine.svelte";
  import { overridesApply, sameNames } from "../lib/library";
  import Marked from "../lib/Marked.svelte";
  import { act } from "../lib/notice.svelte";
  import Path from "../lib/Path.svelte";
  import { reason } from "../lib/presets";
  import { LibrarySearch } from "../lib/search.svelte";
  import { scrollable } from "../lib/scrollable";
  import { componentDifferences, needsReview, plural, primaryNeed, shortPaths, typesOf } from "../lib/session";
  import { byTag, matchesTag, untagged } from "../lib/tags";
  import { regainFocus } from "../lib/trap";
  import type { View } from "../lib/view";
  import NameNotes from "./NameNotes.svelte";
  import PresetToggle from "./PresetToggle.svelte";
  import SearchResult from "./SearchResult.svelte";
  import SearchStatus from "./SearchStatus.svelte";
  import TagEditor from "./TagEditor.svelte";
  import TagNotes from "./TagNotes.svelte";

  let { client, view, session, reviewing, oninstall, onreport }: { reviewing: boolean; oninstall: () => void; onreport: () => void; client: Client; view: View; session: State } = $props();

  const types = $derived(["", ...typesOf(session)]);
  let picked = $state<ComponentType>("");
  const type = $derived(types.includes(picked) ? picked : (types[0] ?? ""));
  const ofType = $derived(session.components.filter((c) => !type || c.type === type));
  const additions = $derived(session.updates.filter(u => !u.postponed).flatMap(update =>
    update.components.filter(c => c.change === "added" && (!type || c.type === type))
      .map(c => ({ update, component: c })),
  ));
  const origins = $derived([...new Set([...ofType.map(c => c.origin), ...additions.map(a => a.update.source.label)])]);

  let destination = $state("");
  let differences = $state(false);
  let reviewId = $state("");
  const differs = $derived(componentDifferences(session.status));
  let matrix = $state(false);
  let updatesOnly = $state(false);
  let updateId = $state("");
  const update = $derived(session.updates.find(u => u.id && u.id === updateId));
  let componentId = $state("");
  function showUpdate(c: Component) {
    componentId = c.id;
    updateId = session.updates.find(u => u.components.some(item => item.id === c.id))?.id ?? "";
  }

  /** Clears every filter but the search text. */
  function clearFilters() {
    picked = origin = destination = pickedTag = "";
    updatesOnly = differences = false;
  }

  function resetFilters() {
    clearFilters();
    query = "";
  }

  function showAllMatches() {
    clearFilters();
    if (reviewing) location.hash = "#components";
  }

  let query = $state("");
  const typed = $derived(query.trim());
  // Names match at once, from the state. The files are searched in the
  // server; its hits join the list when they arrive. Both only narrow the
  // list: the review count and the plan come from the whole session.
  const search = untrack(() => new LibrarySearch(client));
  // its own value: the view is a new object on every event of the client
  const revision = $derived(view.shown);
  $effect(() => {
    const text = query;
    const at = revision;
    untrack(() => search.want(text, at));
  });
  $effect(() => () => search.stop());
  const hits = $derived(new Map(search.result?.hits.map((h) => [h.id, h])));
  const namesOf = $derived(sameNames(session.components));
  const namesKnown = $derived(overridesApply(session));
  function matches(c: Component): boolean {
    const q = typed.toLowerCase();
    return !q || hits.has(c.id) || [c.installed.label, c.name, c.origin].some((n) => n.toLowerCase().includes(q));
  }
  let origin = $state("");
  const tags = $derived(byTag(ofType));
  const withoutTags = $derived(ofType.filter((c) => !c.tags.length).length);
  const tagged = $derived(session.components.some((c) => c.tags.length));
  let pickedTag = $state("");
  // a tag that left the library filters nothing
  const tag = $derived(tagged && (pickedTag === untagged || session.components.some((c) => matchesTag(c, pickedTag))) ? pickedTag : "");
  const proposed = $derived(additions.filter(({ update, component: c }) =>
    !reviewing && !differences && !matrix &&
    (!destination || c.destinations.includes(destination)) &&
    (!origin || update.source.label === origin) && (!tag || tag === untagged) &&
    c.key.label.toLowerCase().includes(typed.toLowerCase()),
  ));
  const comps = $derived(
    ofType.filter(
      (c) =>
        (!reviewing || needsReview(c)) && (!updatesOnly || !!c.update) &&
        (!destination || c.runtimes[destination] === "included") &&
        (!differences || differs(c, destination)) &&
        (!origin || c.origin === origin) && matchesTag(c, tag) &&
        matches(c),
    ).sort((a,b) => Number(needsReview(b)) - Number(needsReview(a))),
  );
  const hidden = $derived(
    typed ? session.components.filter(matches).length - comps.length : 0,
  );

  // Keep focused controls clear of the pinned name column and sticky header.
  function reveal(e: FocusEvent) {
    const box = e.currentTarget as HTMLElement;
    const t = e.target as HTMLElement;
    if (t === box) return;
    requestAnimationFrame(() => {
      const r = t.getBoundingClientRect();
      const b = box.getBoundingClientRect();
      const right = b.left + box.clientLeft + box.clientWidth;
      const bottom = b.top + box.clientTop + box.clientHeight;
      const name = box.querySelector<HTMLElement>("thead th.name-col");
      const nameEdge = name && !t.closest(".name-col") ? name.getBoundingClientRect().right : 0;
      const head = t.closest("thead") ? null : box.querySelector<HTMLElement>("thead th");
      const headEdge = head ? head.getBoundingClientRect().bottom : 0;
      if (r.right > right - 4) box.scrollLeft += r.right + 8 - right;
      else if (nameEdge > 0 && r.left < nameEdge + 4) box.scrollLeft -= nameEdge + 8 - r.left;
      if (r.bottom > bottom - 4) box.scrollTop += r.bottom + 8 - bottom;
      else if (headEdge > 0 && r.top < headEdge + 4) box.scrollTop -= headEdge + 8 - r.top;
    });
  }

  function onTabKey(e: KeyboardEvent) {
    if (types.length < 2) return;
    const idx = types.indexOf(type);
    let next: number;
    if (e.key === "ArrowRight") next = (idx + 1) % types.length;
    else if (e.key === "ArrowLeft") next = (idx - 1 + types.length) % types.length;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = types.length - 1;
    else return;
    e.preventDefault();
    const target = types[next];
    if (target === undefined) return;
    picked = target;
    origin = "";
    queueMicrotask(() => document.getElementById(`type-tab-${target}`)?.focus());
  }

  let openKey = $state("");
  const open = $derived(comps.find((c) => c.id === openKey) ?? null);
  $effect(() => {
    if (openKey && !open) openKey = "";
  });

  /** A file of the open component; `at` names the line a search found. */
  let preview = $state.raw<{ id: string; label: string; file: FileResponse; at: { line: number; query: string } | null } | null>(null);
  const shownPreview = $derived(preview && open && preview.id === open.id && preview.file.revision === view.shown ? preview : null);
  let destDiff = $state.raw<{ path: string; d: DiffResponse } | null>(null);
  const shownDiff = $derived(destDiff && destDiff.d.revision === view.shown ? destDiff : null);
  let rename = $state("");

  const overridden = $derived(!!open && session.overrides.some((o) => o.key.ref === open?.key.ref));
  const prefixes = $derived(shortPaths(session));

  const openRecords = $derived(
    open ? session.records.filter((r) => r.componentId === open.id) : [],
  );

  /** Status codes other than OK for one planned file of the open component. */
  function fileIssues(r: PlanRecord): string[] {
    return session.status.filter((v) => v.owner === r.owner && v.destination.ref === r.destination.ref && v.code !== "OK").map((v) => v.code);
  }

  const approvalText: Record<Component["approval"], string> = {
    own: "Own component, no review needed",
    approved: "Approved",
    "needs-review": "Needs review",
    refused: "Cannot be approved",
  };

  function selectedOn(rt: Runtime): number {
    return ofType.filter((c) => c.runtimes[rt.name] === "included").length;
  }

  function available(rt: Runtime): number {
    return ofType.filter((c) => (c.runtimes[rt.name] ?? "unsupported") !== "unsupported").length;
  }

  const bulkType = $derived(type || (new Set(ofType.map(c => c.type)).size === 1 ? ofType[0]?.type ?? "" : ""));
  function isAllSelected(rt: Runtime): boolean {
    const avail = available(rt);
    return avail === 0 || (rt.lists[bulkType]?.mode === "all" && selectedOn(rt) === avail);
  }

  function runtimeDrift(rt: Runtime): { total: number; bad: number } {
    const files = session.status.filter((v) => v.owner === rt.name);
    return { total: files.length, bad: files.filter((v) => v.code !== "OK").length };
  }

  /** A toggle on a runtime that uses a preset, waiting for the choice of what to change. */
  let asking = $state.raw<{ runtime: string; preset: string; component: Component; on: boolean } | null>(null);

  async function toggle(rt: Runtime, c: Component, box: HTMLInputElement) {
    const on = box.checked;
    const preset = rt.lists[c.type]?.preset;
    if (preset) {
      box.checked = !on;
      asking = { runtime: rt.name, preset, component: c, on };
      return;
    }
    const r = await act(`${on ? "Select" : "Deselect"} ${c.installed.label}`, () => client.toggleSelection(rt.name, c.type, c.installed, on));
    if (!r) box.checked = c.runtimes[rt.name] === "included";
  }

  async function selectAll(rt: Runtime) {
    const t = bulkType;
    await act(`Select all ${t} on ${rt.name}`, () => client.setExclude(rt.name, t, () => []));
  }

  function openInspector(c: Component) {
    openKey = c.id;
    preview = null;
    destDiff = null;
    rename = session.overrides.find((o) => o.key.ref === c.key.ref)?.installed ?? "";
  }

  function closeInspector() {
    openKey = "";
    preview = null;
    destDiff = null;
  }

  async function showPreview(c: Component) {
    const f = await act("Preview", () => client.file(c.preview));
    if (f && client.isShown(f.revision)) preview = { id: c.id, label: c.preview.label, file: f, at: null };
  }

  /** Opens the component's details, and over them the file at the match. */
  async function openMatch(c: Component, m: SearchMatch) {
    const path = m.path;
    const found = search.result?.query ?? "";
    openInspector(c);
    if (!path) return;
    const f = await act("Open file", () => client.file(path));
    if (f && client.isShown(f.revision)) preview = { id: c.id, label: path.label, file: f, at: { line: m.line, query: found } };
  }

  async function showDestDiff(r: PlanRecord) {
    const d = await act("Diff", () => client.diff(r.destination));
    if (d && client.isShown(d.revision)) destDiff = { path: r.destination.label, d };
  }

  async function setOverride(c: Component) {
    const name = rename.trim();
    await act("Rename component", () => client.setOverride(c.key, name));
    regainFocus();
  }

  function reviewComponent(c: Component) {
    const key = c.key;
    closeInspector();
    reviewId = c.id;
    void act("Review", () => client.vet(key));
  }

  const notInstalledTitle = (rt: Runtime) => `No ${rt.name} folder found in home directory. Install will still write its files.`;

  const statusLine = $derived.by(() => {
    const need = primaryNeed(session);
    switch (need?.kind) {
      case "plan":
        return { text: "Config has an error that blocks install.", tone: "error", href: "#files", link: "View error" };
      case "check":
        return { text: `${plural(need.count, "check error")} block${need.count === 1 ? "s" : ""} install.`, tone: "error", href: "#files", link: "View errors" };
      case "review":
        return { text: `${plural(need.count, "vendored component")} waiting for review before install.`, tone: "warn", href: "#review", link: "Review" };
      case "drift":
        return { text: `${need.count} of ${plural(session.status.length, "installed file")} differ from your config.`, tone: "", href: "#files", link: "View files" };
    }
    if (session.status.length === 0) return { text: "Choose what each runtime uses, then preview the installation.", tone: "", href: "", link: "" };
    return { text: `All ${plural(session.status.length, "installed file")} match your config.`, tone: "", href: "", link: "" };
  });
</script>

{#snippet selectAllButton(rt: Runtime)}
  {#if rt.lists[bulkType]?.preset}<a class="from-preset" href="#runtimes" title="Change this in Runtimes">Preset {rt.lists[bulkType]?.preset}</a>
  {:else if bulkType}<button class="text small sel-all" disabled={!!view.job || isAllSelected(rt)} onclick={() => selectAll(rt)}>Select all</button>{/if}
{/snippet}

{#snippet actions(c: Component)}
  {#if needsReview(c)}
    <button class="small warn" disabled={!!view.job} onclick={() => reviewComponent(c)}>{c.refused ? "Review refusal" : "Review"}</button>
  {:else if c.approval === "approved"}
    <span class="sub">Approved</span>
  {/if}
  {#if c.update}
    <button class="small" onclick={() => showUpdate(c)}>{c.update === "reviewed" ? "Reviewed" : "Review update"}</button>
  {/if}
{/snippet}

<div class="page-head">
  <div>
    <h1>Components</h1>
    {#if reviewing}<a href="#components">Needs review ×</a>{/if}
    <p class="subhead" class:error={statusLine.tone === "error"} class:warn={statusLine.tone === "warn"}>
      {statusLine.text}{#if statusLine.href} <a href={statusLine.href}>{statusLine.link}</a>{/if}
    </p>
  </div>
  <div class="actions">
    {#if session.sources.length}
      <button disabled={!!view.job || view.startingJob || !!session.dirty.length} onclick={() => checkUpdates(client)}>Check for updates</button>
    {/if}
    <button aria-pressed={matrix} onclick={() => matrix = !matrix}>{matrix ? "Show library" : "Edit destinations"}</button>
  </div>
</div>

<div class="controls">
  <div class="segmented" role="tablist" aria-label="Component type">
    {#each types as t (t)}
      {@const n = session.components.filter((c) => !t || c.type === t).length}
      <button
        id={`type-tab-${t}`}
        role="tab"
        aria-selected={t === type}
        aria-controls="components-panel"
        tabindex={t === type ? 0 : -1}
        class:on={t === type}
        onkeydown={onTabKey}
        onclick={() => ((picked = t), (origin = ""))}
      >
        <span class="cap">{t || "All"}</span><span class="seg-count num">{n}</span>
      </button>
    {/each}
  </div>

  <div class="filters">
    <input type="search" placeholder="Search names and files…" aria-label="Search components" bind:value={query} />
    <select aria-label="Destination" bind:value={destination}>
      <option value="">All destinations</option>
      {#each session.runtimes as rt (rt.name)}<option value={rt.name}>{rt.name}</option>{/each}
    </select>
    {#if session.sources.length || updatesOnly}
      <label><input type="checkbox" bind:checked={updatesOnly} /> Updates</label>
    {/if}
    <label><input type="checkbox" bind:checked={differences} /> Files differ</label>
    {#if tagged}
      <select class="tag-filter" aria-label="Tag" value={tag} onchange={(e) => (pickedTag = e.currentTarget.value)}>
        <option value="">All tags</option>
        <option value={untagged}>No tags ({withoutTags})</option>
        {#if tag && tag !== untagged && !tags.some(([t]) => t === tag)}<option value={tag}>{tag} (0)</option>{/if}
        {#each tags as [t, n] (t)}<option value={t}>{t} ({n})</option>{/each}
      </select>
    {/if}
    {#if origins.length > 1 || origin}
      <select bind:value={origin} aria-label="Origin">
        <option value="">All origins</option>
        {#each origins as o (o)}<option value={o}>{o}</option>{/each}
      </select>
    {/if}
  </div>
</div>

<TagNotes {client} {view} tags={session.tags} />

{#if typed}
  <SearchStatus {search} {session} shown={comps.length + proposed.length} {hidden} {matrix} waiting={!!view.job} onshowall={showAllMatches} />
{/if}

<div id="components-panel" role="tabpanel" aria-labelledby={`type-tab-${type}`}>
{#if ofType.length === 0 && !proposed.length}
  <div class="group-card">
    <p class="empty">No {type || "components"} in this config yet. Add local files or <a href="#sources">add a repository</a>.</p>
  </div>
{:else if comps.length === 0 && !proposed.length}
  <div class="group-card">
    {#if reviewing && !session.components.some(needsReview)}
      <p class="empty">All selected components are approved. <a href="#components">Show all components</a></p>
    {:else}
    <p class="empty">
      {#if typed && search.pending}No names match so far. The files are still being searched.
      {:else if typed}No {type || "components"} match this search{origin || destination || tag || updatesOnly || differences || reviewing ? " and the filters" : ""}.
      {:else}No {type || "components"} match this filter.{/if}
      <button class="text small" onclick={resetFilters}>Clear filters</button></p>
    {/if}
  </div>
{:else if !matrix}
  <ul class="group-card library">
    {#each comps as c (c.id)}
      <li>
        <div class="identity">
          <button class="name" aria-expanded={c.id === openKey} onclick={() => openInspector(c)}>
            <span class="t"><Marked text={c.installed.label} query={typed} /></span>
          </button>
          <div class="muted">{c.type} · <span class="t">{c.origin}</span>
            {#if c.installed.label !== c.name} · originally <span class="t"><Marked text={c.name} query={typed} /></span>{/if}
          </div>
          {#if c.tags.length}<div class="muted tags">Tags: <span class="t">{c.tags.join(", ")}</span></div>{/if}
        </div>
        <div class="destinations">
          {#each session.runtimes.filter(rt => c.runtimes[rt.name] === "included") as rt (rt.name)}
            {#if differs(c, rt.name)}
              <button class="pill warning" title="Show the files that differ" onclick={() => openInspector(c)}>{rt.name} · files differ</button>
            {:else}
              <span class="pill">{rt.name}</span>
            {/if}
          {:else}
            <span class="muted">Not selected</span>
          {/each}
        </div>
        <div class="actions">{@render actions(c)}</div>
        {#if typed}
          <SearchResult component={c} names={namesOf(c)} {namesKnown} hit={hits.get(c.id)} query={search.result?.query ?? ""} onopen={(m) => openMatch(c, m)} />
        {/if}
      </li>
    {/each}
    {#each proposed as item (item.component.id)}
      {@const c = item.component}
      <li>
        <div class="identity">
          <strong class="t">{c.name}</strong>
          <div class="muted">{c.type} · <span class="t">{item.update.source.label}</span> · Proposed addition</div>
        </div>
        <div class="destinations">{c.destinations.join(", ") || "Not selected"}</div>
        <button class="small" onclick={() => { componentId = c.id; updateId = item.update.id; }}>
          {c.approval === "reviewed" || c.approval === "approved" ? "Reviewed" : "Review update"}
        </button>
      </li>
    {/each}
  </ul>
{:else}
  <ul class="phone-runtimes group-card">
    {#each session.runtimes.filter((r) => !type || r.types.includes(type)) as rt (rt.name)}
      {@const d = runtimeDrift(rt)}
      <li>
        <div class="prt-info">
          <span class="rt-name">{rt.name}</span>
          <span class="rt-meta num">
            {selectedOn(rt)} of {available(rt)} selected
            {#if d.bad > 0}· <a href="#files">{d.bad} differ</a>{/if}
            {#if !rt.installed}· <span title={notInstalledTitle(rt)}>Not installed</span>{/if}
          </span>
        </div>
        {@render selectAllButton(rt)}
      </li>
    {/each}
  </ul>

  <div class="group-card matrix-wrap">
    <div class="scroll" use:scrollable={"Components"} onfocusin={reveal}>
      <table class="matrix">
        <thead>
          <tr>
            <th class="name-col">Component</th>
            <th class="origin-col">Origin</th>
            {#each session.runtimes as rt (rt.name)}
              {@const takes = !type || rt.types.includes(type)}
              {@const d = runtimeDrift(rt)}
              <th class="rt" class:off={!takes}>
                <div class="rt-head">
                  <span class="rt-name">{rt.name}</span>
                  {#if d.total > 0}
                    <span class="rt-dot" class:ok-dot={d.bad === 0} class:bad-dot={d.bad > 0} title={d.bad === 0 ? "In sync" : `${d.bad} of ${d.total} files differ`}></span>
                  {/if}
                </div>
                {#if takes}
                  <div class="rt-sub num">{selectedOn(rt)} of {available(rt)} selected</div>
                  <div class="switch">{@render selectAllButton(rt)}</div>
                {:else}
                  <div class="rt-sub">Not supported</div>
                {/if}
                {#if !rt.installed}<div class="rt-sub muted-dim" title={notInstalledTitle(rt)}>Not installed</div>{/if}
              </th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each comps as c (c.id)}
            <tr class:selected={c.id === openKey}>
              <td class="name-col">
                <button class="name" aria-expanded={c.id === openKey} onclick={() => openInspector(c)}>
                  <span class="t">{c.installed.label}</span>
                </button>
                {#if c.installed.label !== c.name}
                  <div class="sub">originally <span class="t">{c.name}</span></div>
                {/if}
                <div class="sub">{c.type}{#if !c.selected} · Not selected{/if}</div>
                {@render actions(c)}
              </td>
              <td class="origin-col t" title={c.origin}>{c.origin}</td>
              {#each session.runtimes as rt (rt.name)}
                {@const st = c.runtimes[rt.name] ?? "unsupported"}
                <td class="rt">
                  {#if st === "unsupported"}
                    <span class="dash" title="This runtime does not support this component type">–</span>
                  {:else}
                    <label class="cell">
                      <input
                        type="checkbox"
                        aria-label={`${c.installed.label} on ${rt.name}`}
                        disabled={!!view.job}
                        checked={st === "included"}
                        onchange={(e) => toggle(rt, c, e.currentTarget)}
                      />
                      <span class="rt-label">{rt.name}</span>
                      {#if differs(c, rt.name)}<span class="rt-dot bad-dot" title="Files differ"></span>{/if}
                    </label>
                  {/if}
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
{/if}
</div>

{#if update}
  <UpdatePanel {client} {view} {session} {update} {componentId} {onreport} onclose={() => updateId = ""} />
{/if}
{#if reviewId}
  <Drawer title="Review" onclose={() => reviewId = ""}>
    <Review {client} {view} {session} {reviewId} oninstall={() => { reviewId = ""; oninstall(); }} />
  </Drawer>
{/if}

{#if open}
  <Drawer title={open.installed.label} path={open.key.label} width="narrow" onclose={closeInspector}>
    <dl class="facts">
      <dt>Type</dt><dd class="cap">{open.type}</dd>
      <dt>Origin</dt><dd>{#if open.vendored}vendored from <span class="t">{open.origin}</span>{:else}<span class="t">{open.origin}</span>{/if}</dd>
      {#if open.vendored}<dt>Pin</dt><dd class="mono t">{open.pins.join(", ") || "Not pinned"}</dd>{/if}
      {#if open.installed.label !== open.name}<dt>Original name</dt><dd class="t">{open.name}</dd>{/if}
      <dt>Approval</dt>
      <dd>
        <span class:warn={needsReview(open)}>{approvalText[open.approval]}{#if needsReview(open)}. This blocks install.{/if}</span>
        {#if open.refused}<div class="error t line-scroll">{open.refused}</div>{/if}
      </dd>
    </dl>

    <div class="section">
      <h3>Install into</h3>
      {#each session.runtimes as rt (rt.name)}
        {@const state = open.runtimes[rt.name] ?? "unsupported"}
        <label class="row">
          <input type="checkbox" checked={state === "included"} disabled={!!view.job || state === "unsupported"}
            aria-describedby={state === "included" ? `reason-${rt.name}` : undefined}
            onchange={(e) => toggle(rt, open, e.currentTarget)} />
          {rt.name}
          {#if state === "unsupported"} · Unsupported type{:else if !rt.installed} · Folder absent{/if}
          {#if differs(open, rt.name)} · Files differ{/if}
        </label>
        {#if state === "included"}<p class="reason" id={`reason-${rt.name}`}>Selected by: {reason(session, rt, open.type)}</p>{/if}
      {/each}
    </div>
    <TagEditor {client} {view} component={open} known={byTag(session.components)} />

    <div class="section">
      <h3>Installed name</h3>
      <form
        class="row"
        onsubmit={(e) => {
          e.preventDefault();
          void setOverride(open);
        }}
      >
        <input type="text" aria-label="Installed name" bind:value={rename} placeholder={open.name} />
        <button type="submit" disabled={!!view.job || (!rename.trim() && !overridden)}>{rename.trim() || !overridden ? "Set" : "Reset"}</button>
      </form>
      <p class="hint">Install this component under a different name. Clear it to reset.</p>
      <NameNotes component={open} names={namesOf(open)} {namesKnown} />
    </div>

    {#if openRecords.length > 0}
      <div class="section">
        <h3>Destinations</h3>
        <ul class="dest-list">
          {#each openRecords as r, i (i)}
            <li>
              <span class="dest-owner">{r.owner}{#each fileIssues(r) as code, j (j)} <span class="pill warning">{code}</span>{/each}</span>
              <button class="dest-link" title="Diff installed file against plan" onclick={() => showDestDiff(r)}>
                <Path label={r.destination.label} {prefixes} />
              </button>
            </li>
          {/each}
        </ul>
      </div>
    {/if}

    <div class="row">
      <button onclick={() => showPreview(open)}>Preview file</button>
      {#if open.vendored}
        <button disabled={!!view.job} onclick={() => reviewComponent(open)}>Review component</button>
      {/if}
    </div>
  </Drawer>
{/if}

{#if asking}
  <PresetToggle {client} {view} {session} {...asking} onclose={() => (asking = null)} />
{/if}

{#if open && shownPreview}
  <Drawer title="Preview" path={shownPreview.label} onclose={() => (preview = null)}>
    {#if shownPreview.at}
      <FileAtLine content={shownPreview.file.content} line={shownPreview.at.line} query={shownPreview.at.query} />
    {:else}
      <pre class="preview">{shownPreview.file.content}</pre>
    {/if}
  </Drawer>
{/if}

{#if shownDiff}
  <Drawer title="File diff" path={shownDiff.path} onclose={() => (destDiff = null)}>
    <Diff files={shownDiff.d.files} from={shownDiff.d.old} to={shownDiff.d.new} />
  </Drawer>
{/if}

<style>
  .library { list-style: none; padding: 0; margin: 0; }
  .library li {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(0, 3fr) auto;
    align-items: center;
    gap: 16px;
    padding: 14px 18px;
  }
  .library li + li { border-top: 1px solid var(--rule); }
  .identity { overflow: auto; }
  .identity .muted { font-size: var(--fs-small); margin-top: 3px; }
  .destinations { display: flex; gap: 6px; flex-wrap: wrap; }
  @media (max-width: 720px) {
    .library li { grid-template-columns: minmax(0, 1fr); gap: 8px; }
    .library .actions:empty { display: none; }
  }

  .cap {
    text-transform: capitalize;
  }
  .controls {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
    margin-bottom: 14px;
  }
  .filters {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .filters input[type="search"] {
    width: 220px;
    max-width: 100%;
  }

  .tag-filter {
    max-width: min(100%, 240px);
  }

  .phone-runtimes {
    display: none;
  }

  .scroll {
    overflow: auto;
    max-height: max(360px, calc(100vh - 240px));
  }
  .matrix thead th {
    position: sticky;
    top: 0;
    z-index: 1;
    background: var(--raised);
    vertical-align: top;
  }
  .matrix th.rt,
  .matrix td.rt {
    text-align: center;
    width: 118px;
    min-width: 100px;
  }
  .rt-head {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
  }
  .rt-name {
    color: var(--text);
    font-size: 13px;
    font-weight: 600;
  }
  .off .rt-name {
    color: var(--subtle);
    font-weight: 500;
  }
  .rt-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    flex: none;
  }
  .ok-dot {
    background: var(--positive);
  }
  .bad-dot {
    background: var(--warning-mark);
  }
  .rt-sub {
    color: var(--muted);
    font-size: 11.5px;
    font-weight: 400;
    margin-top: 2px;
  }
  .muted-dim {
    color: var(--subtle);
  }
  .switch {
    margin-top: 3px;
  }
  .reason {
    margin: 0 0 6px 24px;
    color: var(--muted);
    font-size: var(--fs-small);
  }
  .from-preset {
    font-size: 11.5px;
  }
  .sel-all {
    font-size: 11.5px;
    height: 22px;
    padding: 0 5px;
  }

  .name-col {
    min-width: 200px;
  }
  .matrix .name-col {
    position: sticky;
    left: 0;
    z-index: 1;
    background: var(--surface);
    box-shadow: inset -1px 0 0 var(--rule);
  }
  .matrix thead th.name-col {
    background: var(--raised);
    z-index: 2;
  }
  .matrix tbody tr:hover td,
  .matrix tbody tr:hover td.name-col {
    background: var(--raised);
  }
  .matrix tbody tr.selected td,
  .matrix tbody tr.selected td.name-col {
    background: var(--active);
  }
  .matrix tbody td {
    padding-top: 7px;
    padding-bottom: 7px;
  }
  .sub {
    font-size: 11.5px;
    color: var(--subtle);
    margin-top: 1px;
  }
  .origin-col {
    color: var(--muted);
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .rt-label {
    display: none;
  }
  .cell {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    min-width: 40px;
    min-height: 30px;
    cursor: pointer;
  }
  .dash {
    color: var(--subtle);
  }
  .scroll:global([role="region"][tabindex]:focus-visible) {
    outline-offset: 0;
  }

  /* Inspector contents */
  .facts {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 8px 16px;
    margin: 0;
    font-size: 13px;
  }
  .facts dt {
    color: var(--muted);
  }
  .facts dd {
    margin: 0;
    min-width: 0;
    overflow-x: auto;
  }
  .section {
    display: grid;
    gap: 8px;
    padding-top: 14px;
    border-top: 1px solid var(--rule);
  }
  .section input[type="text"] {
    flex: 1;
    min-width: 0;
  }
  .hint {
    font-size: var(--fs-small);
    color: var(--muted);
  }
  .dest-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 6px;
  }
  .dest-list li {
    display: grid;
    gap: 2px;
    padding: 6px 0;
    border-bottom: 1px solid var(--rule);
  }
  .dest-list li:last-child {
    border-bottom: none;
  }
  .dest-owner {
    font-size: 11.5px;
    font-weight: 500;
    color: var(--muted);
  }
  .dest-link {
    height: auto;
    padding: 0;
    border: none;
    background: none;
    box-shadow: none;
    justify-content: flex-start;
    overflow-x: auto;
    max-width: 100%;
  }
  .dest-link:hover:not(:disabled) {
    background: none;
    text-decoration: underline;
    text-decoration-color: var(--accent);
  }
  .preview {
    font-size: 12.5px;
    line-height: 19px;
  }

  @media (max-width: 900px) {
    .origin-col {
      display: none;
    }
  }

  @media (max-width: 640px) {
    .filters {
      width: 100%;
    }
    .filters input[type="search"] {
      flex: 1;
      width: 100%;
    }
    .scroll {
      max-height: none;
    }
    .phone-runtimes {
      display: grid;
      list-style: none;
      margin: 0 0 12px;
      padding: 0;
    }
    .phone-runtimes li {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
      padding: 10px 14px;
      border-bottom: 1px solid var(--rule);
    }
    .phone-runtimes li:last-child {
      border-bottom: none;
    }
    .prt-info {
      display: grid;
      gap: 2px;
    }
    .rt-meta {
      font-size: var(--fs-small);
      color: var(--muted);
    }
    .matrix,
    .matrix tbody {
      display: block;
    }
    .matrix thead {
      display: none;
    }
    .matrix tbody tr {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      column-gap: 4px;
      padding: 10px 14px;
      border-bottom: 1px solid var(--rule);
    }
    .matrix tbody tr:last-child {
      border-bottom: none;
    }
    .matrix tbody td {
      border: none;
      padding: 0;
    }
    .matrix td.name-col {
      position: static;
      background: none;
      box-shadow: none;
      min-width: 0;
      flex: 1 1 auto;
      margin-right: 8px;
    }
    .matrix tbody tr::after {
      content: "";
      flex-basis: 100%;
      order: 1;
    }
    .matrix td.rt {
      order: 2;
      width: auto;
      min-width: 0;
      flex: none;
      margin-left: -8px;
      margin-right: 10px;
    }
    .cell {
      min-height: 36px;
      padding: 0 8px;
      justify-content: flex-start;
    }
    .rt-label {
      display: inline;
      font-size: 12.5px;
      color: var(--muted);
    }
    .dash {
      display: none;
    }
  }
</style>
