<script lang="ts">
  import type { Client } from "../api/client";
  import type { Source, State } from "../api/types";
  import { escape } from "../lib/escape";
  import { samePins, shortPins, when } from "../lib/history";
  import { act, say } from "../lib/notice.svelte";
  import { listed } from "../lib/presets";
  import { href } from "../lib/route";
  import { plural } from "../lib/session";
  import { checkUpdates, resumeUpdate, stageRevision } from "../lib/updates";
  import type { View } from "../lib/view";

  // One source: what it is on the left, how it stands on the right.
  let { client, view, session, source: src, onlast, onhistory }: {
    client: Client; view: View; session: State; source: Source; onlast: () => void; onhistory: () => void;
  } = $props();

  const name = $derived(src.name.label);
  const busy = $derived(!!view.job || view.startingJob);
  const locked = $derived(busy || !!session.dirty.length);
  const count = $derived(session.components.filter((c) => c.origin === name).length);

  // --- how it stands ---
  const update = $derived(session.updates.find((u) => u.source.ref === src.name.ref) ?? null);
  const available = $derived(update?.result === "available" && !update.postponed ? update : null);
  const put = $derived(session.postponed.find((p) => p.source.ref === src.name.ref) ?? null);
  /** A revision taken up again is an available update, not a postponed one. */
  const taken = $derived(!!put && !!available && samePins(available.proposedPins, put.pins));
  const postponed = $derived.by(() => {
    if (put) return taken ? null : { id: put.id, pins: put.pins, at: put.at, note: put.note };
    // put off while the source was at another pin, and found again now
    return update?.postponed ? { id: "", pins: update.proposedPins, at: "", note: "" } : null;
  });
  const moved = $derived(!!put && !!available && !available.returning && !taken);
  const runtimes = $derived([...new Set(available?.components.flatMap((c) => c.destinations))].sort());
  const waiting = $derived(available?.components.filter((c) => c.approval === "needs-review").length ?? 0);

  const effect = $derived.by(() => {
    if (!available) return "";
    if (available.pinOnly) return "No file changes, only the pin.";
    const by = (change: string) => available.components.filter((c) => c.change === change).map((c) => c.name);
    const some = (names: string[]) => (names.length > 4 ? `${names.slice(0, 3).join(", ")} and ${names.length - 3} more` : listed(names));
    return [["Adds", by("added")] as const, ["Changes", by("changed")] as const, ["Removes", by("removed")] as const]
      .filter(([, names]) => names.length)
      .map(([verb, names]) => `${verb} ${some(names)}.`)
      .join(" ");
  });

  const open = () => (location.hash = href("update", src.name.ref));
  async function resume() {
    if (await resumeUpdate(client, src.name)) open();
  }
  async function stageExact(id: string) {
    if (await stageRevision(client, src.name, id)) open();
  }
  function browse() {
    location.hash = href("add");
    void act("Read the repository", () => client.browse({ source: src.name }));
  }

  // --- the ref ---
  let editing = $state(false);
  let typed = $state("");
  let change = $state<HTMLButtonElement | null>(null);
  const focusOnShow = (node: HTMLInputElement) => node.select();
  function stop() {
    editing = false;
    queueMicrotask(() => change?.focus());
  }
  async function setRef() {
    const ref = typed.trim();
    if (!ref || !(await act("Change the ref", () => client.setRef(src.name, ref)))) return;
    stop();
    say(`${name} now follows ${ref}. Its files stay at the pin until you check for updates.`, false, { label: `Check ${name}`, run: () => void checkUpdates(client, src) });
  }
</script>

<section class="board pad" aria-label={name} data-testid="source">
  <div class="what">
    <h2 class="t">{name}</h2>
    <p class="mono steel t">{src.url}</p>
    <dl>
      <dt>Ref</dt>
      <dd>
        {#if editing}
          <form
            class="row"
            use:escape={stop}
            onsubmit={(e) => {
              e.preventDefault();
              void setRef();
            }}
          >
            <input type="text" size="14" aria-label={`git ref of ${name}`} bind:value={typed} use:focusOnShow />
            <button type="submit" class="compact" disabled={!typed.trim() || busy}>Set</button>
            <button type="button" class="compact" onclick={stop}>Cancel</button>
          </form>
        {:else}
          <span class="mono t">{src.gitRef}</span>
          <button class="plain small" bind:this={change} disabled={busy} onclick={() => { typed = src.gitRef; editing = true; }}>Change</button>
        {/if}
      </dd>
      <dt>Pin</dt>
      <dd>{#if src.pin}<span class="mono" title={src.pin}>{src.pin.slice(0, 10)}</span>{:else}Not pinned yet{/if}</dd>
      <dt>Takes</dt>
      <dd>
        {#if src.includePaths.length}
          <details>
            <summary>{plural(count, "component")}, from {plural(src.includePaths.length, "path")}</summary>
            {#each src.includePaths as p (p)}<p class="mono steel t">{p}</p>{/each}
          </details>
        {:else}{plural(count, "component")}, everything in the repository{/if}
      </dd>
    </dl>
  </div>

  <div class="stand">
    {#if available}
      <div class="callout">
        <h3>{available.returning ? "An earlier revision is ready to review" : available.stale ? "This check expired" : "Update available"}</h3>
        {#if available.stale}
          <p>Something in your config changed after it. Check again to review the update.</p>
        {:else}
          <p class="t">{effect} {runtimes.length ? `Affects ${listed(runtimes)}.` : "No runtime selects what changes."}</p>
          {#if waiting}<p>{plural(waiting, "component")} {waiting === 1 ? "needs" : "need"} your review.</p>{/if}
          <p class="small">
            {#if samePins(available.currentPins, available.proposedPins)}The pin stays at <span class="mono t">{shortPins(available.proposedPins)}</span>{:else}From <span class="mono t">{shortPins(available.currentPins)}</span> to <span class="mono t">{shortPins(available.proposedPins)}</span>{/if}, checked {when(available.checkedAt)}
          </p>
          {#if moved && put}<p class="small">The ref now names another revision than the one you postponed, <span class="mono t">{shortPins(put.pins)}</span>.</p>{/if}
        {/if}
        <div class="row">
          {#if available.stale}
            <button class="primary" aria-label={`Check ${name}`} disabled={locked} onclick={() => checkUpdates(client, src)}>Check again</button>
          {:else}
            <a class="button primary" href={href("update", src.name.ref)}>Review update</a>
          {/if}
          <button disabled={busy} onclick={() => act("Discard the update", () => client.discardUpdate(available.id))}>Discard</button>
        </div>
      </div>
    {/if}

    {#if postponed}
      <div data-testid="postponed">
        <h3>Postponed{postponed.at ? ` ${when(postponed.at)}` : ""}</h3>
        <p>You put off the update to <span class="mono t">{shortPins(postponed.pins)}</span>. Nothing in your config changed.</p>
        {#if postponed.note}<p class="t">Your reason: {postponed.note}</p>{/if}
        {#if postponed.id && available}
          <button disabled={locked} title="This takes the place of the update above" onclick={() => stageExact(postponed.id)}>Review this revision</button>
        {:else}
          <button disabled={locked} title="Checks the source again before you review it" onclick={resume}>Resume review</button>
        {/if}
      </div>
    {/if}

    {#if update?.error}
      <div data-testid="failed">
        <h3 class="bad">The last check failed</h3>
        <p class="t">{update.error}</p>
        {#if update.result !== "failed"}<p class="steel small">The update that an earlier check found is still here.</p>{/if}
      </div>
    {:else if update?.result === "unchanged"}
      <h3>Up to date</h3>
      <p class="steel">Checked {when(update.checkedAt)}</p>
    {:else if !update && !postponed}
      <p class="steel">Not checked since dotcrate-ui started.</p>
    {/if}

    <div class="row acts">
      {#if !available?.stale}<button aria-label={`Check ${name}`} disabled={locked} onclick={() => checkUpdates(client, src)}>{update?.error ? "Check again" : "Check"}</button>{/if}
      <button aria-label={`Browse ${name}`} disabled={busy} onclick={browse}>Browse for more</button>
      <button class="plain" aria-label={`Last change of ${name}`} onclick={onlast}>Last change</button>
      <button class="plain" aria-label={`History of ${name}`} disabled={busy} onclick={onhistory}>History</button>
    </div>
  </div>
</section>

<style>
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: 16px 32px;
    margin-bottom: 14px;
  }
  .what,
  .stand,
  .stand > div:not(.row) {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    justify-items: start;
    gap: 6px;
  }
  .stand {
    gap: 14px;
  }
  .stand > .callout {
    justify-self: stretch;
  }
  .stand > h3 + p {
    margin-top: -12px;
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 5px 16px;
    margin: 6px 0 0;
  }
  dt {
    color: var(--steel);
  }
  dd {
    margin: 0;
  }
  dd .plain {
    margin-left: 8px;
  }
  summary {
    cursor: pointer;
  }
  .acts {
    gap: 8px 14px;
  }
  @media (max-width: 820px) {
    section {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
