<script lang="ts">
  import type { Client } from "../api/client";
  import type { DiffResponse, PlanRecord, Ref, State, Verdict } from "../api/types";
  import { effectOf, outcome, placeOf, shortName, titleOf, type Place } from "../lib/changes";
  import Diff from "../lib/Diff.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import { packsOf, recordFinder } from "../lib/files";
  import { openWhen } from "../lib/fold";
  import { act } from "../lib/notice.svelte";
  import Path from "../lib/Path.svelte";
  import { href } from "../lib/route";
  import { pathHas, plural, shortPaths, typeName } from "../lib/session";
  import type { View } from "../lib/view";
  import Backups from "./Backups.svelte";

  // Every file DotCrate manages: by runtime, and in it by component.
  let { client, view, session, runtime }: { client: Client; view: View; session: State; runtime: string } = $props();

  const prefixes = $derived(shortPaths(session));
  const owners = $derived([...new Set(session.status.map((v) => v.runtime))]);
  const only = $derived(owners.includes(runtime) ? runtime : "");
  let query = $state("");
  const typed = $derived(query.trim().toLowerCase());
  const shown = $derived(
    session.status.filter((v) => (!only || v.runtime === only) && (!typed || pathHas(v.destination.label, typed, prefixes) || v.installed.toLowerCase().includes(typed))),
  );

  const rank: Record<Place, number> = { runtime: 0, elsewhere: 1, index: 2 };
  const sections = $derived.by(() => {
    const out: { title: string; place: Place; files: Verdict[] }[] = [];
    for (const v of shown) {
      const place = placeOf(v);
      const title = titleOf(place, v.runtime);
      const section = out.find((s) => s.title === title);
      if (section) section.files.push(v);
      else out.push({ title, place, files: [v] });
    }
    return out.sort((a, b) => rank[a.place] - rank[b.place]);
  });
  /** The files that belong to no component. */
  const loose: Record<Place, string> = { runtime: "Instructions and settings", elsewhere: "Left by an earlier install", index: "The index" };

  const recordOf = $derived(recordFinder(session));

  let source = $state.raw<{ path: string; content: string; revision: number } | null>(null);
  let diff = $state.raw<{ path: string; d: DiffResponse } | null>(null);
  let backups = $state.raw<Ref | null>(null);

  async function showSource(path: Ref) {
    const f = await act("Read the source file", () => client.file(path));
    if (f && client.isShown(f.revision)) source = { path: path.label, content: f.content, revision: f.revision };
  }
  async function compare(dest: Ref) {
    const d = await act("Compare", () => client.diff(dest));
    if (d && client.isShown(d.revision)) diff = { path: dest.label, d };
  }

  const kinds: Record<PlanRecord["kind"], string> = { render: "", seed: "written once, then yours", merge: "" };
  const differ = (files: Verdict[]) => files.filter(effectOf).length;
</script>

{#if session.planError}
  <p class="board empty">Your config has an error, so there is no plan to compare the files with. <a href={href("install", "checks")}>See the error</a></p>
{:else if !session.status.length}
  <p class="board empty">DotCrate manages no files yet. <a href={href("components")}>Choose components</a> for a runtime first.</p>
{:else}
  <div class="row bar">
    <input type="search" placeholder="Filter by path or component" aria-label="Filter the files" bind:value={query} />
    {#if owners.length > 1}
      <select aria-label="Runtime" value={only} onchange={(e) => location.replace(e.currentTarget.value ? href("install", "files", e.currentTarget.value) : href("install", "files"))}>
        <option value="">Any runtime</option>
        {#each owners.filter(Boolean) as o (o)}<option value={o}>On {o}</option>{/each}
      </select>
    {/if}
    <span class="steel num">{shown.length === session.status.length ? plural(shown.length, "entry", "entries") : `${shown.length} of ${session.status.length} entries`}</span>
  </div>

  {#each sections as { title, place, files } (title)}
    <section class="board pad" aria-label={title}>
      <h2 class:stencil={place === "runtime"}>{title}</h2>
      {#each packsOf(files) as pack (pack.id)}
        <details use:openWhen={!!typed || !pack.type}>
          <summary>
            <span class="t name">{pack.name || loose[place]}</span>
            <span class="steel small">{pack.type ? `${typeName(pack.type)}, ` : ""}{plural(pack.files.length, "file")}</span>
            {#if differ(pack.files)}<span class="differs small">{differ(pack.files)} not as planned</span>{/if}
          </summary>
          {#if pack.folder}<p class="folder"><Path label={pack.folder} {prefixes} /></p>{/if}
          <ul>
            {#each pack.files as v (`${v.destination.ref} ${v.key}`)}
              {@const r = recordOf(v)}
              <li data-testid="file-row">
                <span class="file">
                  {#if pack.folder}<span class="mono t">{shortName(v.destination.label, v.installed)}</span>{:else}<Path label={v.destination.label} {prefixes} />{/if}
                  {#if v.key}<span class="mono steel t">{` key ${v.key}`}</span>{/if}
                  {#if r && kinds[r.kind]}<span class="steel small">{` ${kinds[r.kind]}`}</span>{/if}
                  {#if effectOf(v)}<span class="small t" class:bad={effectOf(v) === "blocked"}>{` next install: ${outcome(v)}`}</span>{/if}
                </span>
                <span class="do">
                  {#if effectOf(v) && effectOf(v) !== "blocked"}<button class="plain small" onclick={() => compare(v.destination)}>Compare</button>{/if}
                  {#if r && place === "runtime"}<button class="plain small" onclick={() => showSource(r.source)}>Source</button>{/if}
                  <button class="plain small" onclick={() => (backups = v.destination)}>Backups</button>
                </span>
              </li>
            {/each}
          </ul>
        </details>
      {/each}
    </section>
  {:else}
    <p class="board empty">No files match this filter.</p>
  {/each}
{/if}

{#if source && source.revision === view.shown}
  <Drawer title="Source file" path={source.path} onclose={() => (source = null)}><pre>{source.content}</pre></Drawer>
{/if}
{#if diff && diff.d.revision === view.shown}
  <Drawer title="What the next install changes" path={diff.path} onclose={() => (diff = null)}><Diff files={diff.d.files} from="the file as it is installed" to="what the next install leaves" bare /></Drawer>
{/if}
{#if backups}
  <Backups {client} {view} dest={backups} onclose={() => (backups = null)} />
{/if}

<style>
  .bar {
    margin-bottom: 12px;
  }
  .bar input {
    flex: 0 1 340px;
  }
  section {
    margin-bottom: 16px;
  }
  h2 {
    margin-bottom: 6px;
  }
  details {
    border-top: 1px solid var(--seam);
  }
  summary {
    padding: 4px 0;
    cursor: pointer;
  }
  .name {
    margin: 0 8px 0 4px;
    font-weight: 500;
  }
  /* what differs has the colour of what the next install changes */
  .differs::before {
    content: "";
    display: inline-block;
    width: 8px;
    height: 8px;
    margin: 0 6px 0 10px;
    border: 1px solid var(--load-edge);
    border-radius: 50%;
    background: var(--load);
  }
  .folder {
    padding-left: 19px;
    color: var(--steel);
  }
  ul {
    margin: 0 0 8px;
    padding: 0 0 0 19px;
    list-style: none;
  }
  li {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 0 20px;
    padding: 3px 0;
  }
  .file {
    flex: 1 1 300px;
    min-width: 0;
  }
  .do {
    display: flex;
    gap: 14px;
  }
  @media (max-width: 720px) {
    .bar input {
      flex-basis: 100%;
    }
  }
</style>
