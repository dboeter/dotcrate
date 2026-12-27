<script lang="ts">
  import type { Client } from "../api/client";
  import type { Component, Review, State } from "../api/types";
  import Dock from "../lib/Dock.svelte";
  import { onItem } from "../lib/inview";
  import { act, describe, say } from "../lib/notice.svelte";
  import { endsReview, ReadingState } from "../lib/reading.svelte";
  import { href } from "../lib/route";
  import { canReview, capital, needsReview, plural, typeName } from "../lib/session";
  import { regainDock } from "../lib/trap";
  import type { View } from "../lib/view";
  import Reading from "./Reading.svelte";

  // The borrowed components that wait for approval, one after the other.
  let { client, view, session, wanted }: { client: Client; view: View; session: State; wanted: string } = $props();

  /** Approved on this visit: they stay in the list, so it does not jump. One that changed since asks for a new review. */
  let done = $state.raw<string[]>([]);
  const queue = $derived(session.components.filter((c) => needsReview(c) || done.includes(c.id) || c.id === wanted));
  const waiting = $derived(queue.filter(needsReview));
  const stands = $derived.by(() => {
    const left = waiting.filter(canReview).length;
    const refused = waiting.length - left;
    const parts = [left ? `${left} left to review` : "", refused ? `${refused} cannot be approved` : ""].filter(Boolean);
    return parts.join(", ") || "Nothing left to review";
  });
  const current = $derived(queue.find((c) => c.id === wanted) ?? waiting[0] ?? null);
  const next = $derived.by(() => {
    const at = current ? queue.indexOf(current) : -1;
    return [...queue.slice(at + 1), ...queue.slice(0, Math.max(at, 0))].find(needsReview) ?? null;
  });

  // --- the review of the current component ---
  const loaded = $derived(view.finished.vet);
  function reviewOf(c: Component): Review | null {
    const r = loaded?.vet?.reviews.find((x) => x.key.ref === c.key.ref && x.type === c.type);
    if (!r || !loaded) return null;
    // a config read after the review was made can hold other files
    return r.digest !== c.digest && view.shown > loaded.revision ? null : r;
  }
  const review = $derived(current && reviewOf(current));
  /** The component the last load was for, so that a failure is shown and not repeated. */
  let asked = $state("");
  /** Why that load failed. */
  let failure = $state("");
  const key = $derived(current ? `${current.id} ${current.digest}` : "");
  async function load(c: Component) {
    const mine = key;
    asked = mine;
    failure = "";
    let why = "";
    const before = client.finished.vet;
    await act("Load the review", () => client.vet(needsReview(c) ? undefined : c.key), undefined, (err) => (why = describe(err)));
    const result = client.finished.vet;
    if (result?.error && result !== before) why = result.error.message;
    // the server reads the config on disk: it can be deselected there, or approved from a terminal
    else if (!why && !reviewOf(c)) why = "your config changed after this page read it";
    // by now another component can be on screen, with a load of its own
    if (asked === mine) failure = why;
  }
  $effect(() => {
    if (!current || review || view.job || view.startingJob || !view.ready || asked === key) return;
    void load(current);
  });
  const problem = $derived(asked === key ? failure : "");

  const reading = $derived(review ? new ReadingState(review) : null);
  /** The review whose approval was refused: its files changed, or the server no longer knows it. */
  let outdated = $state("");
  const phase = $derived.by(() => {
    if (!review || !current) return "loading";
    if (review.refused) return "refused";
    if (review.approved || current.approval === "approved") return "approved";
    if (outdated === review.id || view.reviews.get(review.id) === "gone") return "outdated";
    return "ready";
  });
  const hint = $derived(
    { loading: "", refused: current?.selected ? "It cannot be approved, and nothing installs while a runtime takes it." : "It cannot be approved.", approved: "You approved these files.", outdated: "The files changed after you opened this review.", ready: "" }[phase],
  );

  async function reload() {
    const before = asked;
    await act("Refresh", () => client.refresh());
    // changed files are loaded by the effect above, and two loads would refuse each other
    if (current && asked === before) await load(current);
    regainDock();
  }

  // the address is replaced, so Back leaves the queue instead of walking it
  const goTo = (c: Component | null) => location.replace(c ? href("review", c.id) : href("review"));

  /** An approval is on its way: a second click adds nothing to it. */
  let sending = false;
  async function approve() {
    const [c, r, then] = [current, review, next];
    if (!c || !r || sending) return;
    sending = true;
    const here = location.hash;
    const ok = await act(`Approve ${r.key.label}`, () => client.approve(r.id), undefined, (err) => {
      if (endsReview(err)) outdated = r.id;
    });
    sending = false;
    if (ok) {
      done = [...done, c.id];
      say(`Approved ${r.key.label}.`);
      // not when the reader opened something else meanwhile
      if (location.hash === here) {
        goTo(then);
        window.scrollTo(0, 0);
      }
    }
    // the next one is approved from the same place
    regainDock();
  }
</script>

<div class="page">
  <div class="head">
    <h1>Review</h1>
    <a class="push" href={href("components")}>Back to components</a>
  </div>

  {#if !current}
    <div class="board pad finished">
      {#if done.length}
        <h2>All reviewed</h2>
        <p>You approved {plural(done.length, "component")}. Nothing on your runtimes changed yet: that is what the install is for.</p>
      {:else}
        <h2>Nothing to review</h2>
        <p>Every borrowed component that a runtime selects has your approval.</p>
      {/if}
      <p><a href={href("components")}>See your components</a></p>
    </div>
  {:else}
    <div class="desk">
      <nav class="queue" aria-label="Components to review">
        <p class="steel">{stands}</p>
        <ol>
          {#each queue as c (c.id)}
            <li>
              <a use:onItem={c.id === current.id} href={href("review", c.id)} aria-current={c.id === current.id ? "true" : undefined} onclick={(e) => { e.preventDefault(); goTo(c); window.scrollTo(0, 0); }}>
                <span class="t">{c.installed.label}</span>
                <span class="steel small">
                  {#if c.approval === "approved"}<span class="good">Approved</span>{:else if c.approval === "refused"}<span class="bad">Cannot be approved</span>{:else}{capital(typeName(c.type))} from {c.source || c.origin}{/if}
                </span>
              </a>
            </li>
          {/each}
        </ol>
      </nav>
      {#if reading}
        {#key reading}<Reading {reading} {session} />{/key}
      {:else if problem}
        <div class="callout bad"><p class="t">The review could not be loaded: {problem}</p></div>
      {:else}
        <p class="steel">Loading the review…</p>
      {/if}
    </div>
  {/if}
</div>

{#if current}
  <Dock {client} {view}>
    <p class="say"><span class="t">{review?.key.label ?? current.key.label}</span>{#if hint}<span class="aside">{` ${hint}`}</span>{/if}</p>
    <div class="do">
      {#if next && next.id !== current.id && phase !== "approved"}
        <button onclick={() => { goTo(next); window.scrollTo(0, 0); }}>{phase === "refused" ? "Next component" : "Skip"}</button>
      {/if}
      {#if phase === "outdated" || problem}
        <button class="primary" onclick={reload}>Reload the review</button>
      {:else if phase === "approved"}
        {#if next}<button class="primary" onclick={() => goTo(next)}>Next component</button>{:else}<a class="button primary" href={href("install")}>Preview install</a>{/if}
      {:else if phase === "refused"}
        <a class="button primary" href={href("components", current.id)}>Choose its runtimes</a>
      {:else}
        <button class="primary" aria-label={`Approve ${current.key.label}`} disabled={phase !== "ready" || !reading?.settled} onclick={approve}>Approve</button>
      {/if}
    </div>
  </Dock>
{:else}
  <Dock {client} {view} />
{/if}

<style>
  .finished {
    display: grid;
    gap: 8px;
    max-width: 640px;
  }
</style>
