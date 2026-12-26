<script lang="ts">
  import type { Client } from "../api/client";
  import type { Review, State, UpdateComponent } from "../api/types";
  import Dock from "../lib/Dock.svelte";
  import { samePins } from "../lib/history";
  import { onItem } from "../lib/inview";
  import { tellsMore } from "../lib/jobs";
  import { act, say } from "../lib/notice.svelte";
  import { listed } from "../lib/presets";
  import { endsReview, ReadingState } from "../lib/reading.svelte";
  import { href, isOpen } from "../lib/route";
  import { capital, plural, typeName } from "../lib/session";
  import { useShell } from "../lib/shell";
  import { regainFocus } from "../lib/trap";
  import { checkUpdates } from "../lib/updates";
  import type { View } from "../lib/view";
  import Reading from "./Reading.svelte";

  // One source moves to one other commit: every change it brings, the
  // consent each needs, and then the move itself. Installing is later.
  let { client, view, session, source, wanted }: { client: Client; view: View; session: State; source: string; wanted: string } = $props();

  const shell = useShell();
  const update = $derived(session.updates.find((u) => u.id && !u.postponed && u.source.ref === source) ?? null);
  const busy = $derived(!!view.job || view.startingJob);
  const readable = (c: UpdateComponent) => c.change !== "removed";
  const open = $derived(update?.components.filter((c) => c.approval === "needs-review") ?? []);
  const toReview = $derived(update?.components.filter(readable) ?? []);
  const current = $derived(toReview.find((c) => c.id === wanted) ?? open[0] ?? toReview[0] ?? null);
  const runtimes = $derived([...new Set(update?.components.flatMap((c) => c.destinations))].sort());
  /** The list itself says what needs review, so only the other reasons stand below it. */
  const blockers = $derived((update?.blockers ?? []).filter((b) => !open.length || !b.endsWith(" needs review")));
  const samePin = $derived(!!update && samePins(update.currentPins, update.proposedPins));
  const verb = $derived(update?.returning ? "Return to this revision" : "Update source");

  // --- the review of the current component ---
  let review = $state.raw<Review | null>(null);
  const shown = $derived(review && update && current && review.update === update.id && review.key.ref === current.key.ref && review.type === current.type ? review : null);
  /** What the last load was for, so that a failure waits for the reader instead of repeating itself. */
  let asked = $state("");
  let failed = $state(false);
  $effect(() => {
    const [u, c] = [update, current];
    const mine = `${u?.id} ${c?.id}`;
    if (!u || !c || shown || u.stale || busy || asked === mine) return;
    asked = mine;
    failed = false;
    const fail = () => {
      if (asked === mine) failed = true;
    };
    void act("Load the review", () => client.reviewUpdate(u.id, c), undefined, fail).then((answer) => {
      if (!answer) return;
      if (client.isShown(answer.revision)) review = answer.review;
      else asked = ""; // the config changed meanwhile: ask again for the one on screen
    });
  });

  const reading = $derived(shown ? new ReadingState(shown) : null);
  const needs = $derived(current?.approval === "needs-review");
  const ready = $derived(!!update?.ready && !update.stale && !session.dirty.length);
  const progress = $derived.by(() => {
    if (!update) return "";
    if (update.stale) return "This check expired, because the config changed after it.";
    if (open.length) return `${plural(open.length, "component needs", "components need")} your review before the source can move.`;
    if (update.blockers.length) return "Something in your config stands in the way.";
    return "Everything is reviewed. Your runtimes change only when you install.";
  });

  const goTo = (c: UpdateComponent) => location.replace(href("update", source, c.id));

  /** A consent is on its way: a second click adds nothing to it. */
  let sending = false;
  async function mark() {
    const [r, c] = [shown, current];
    if (!r || !c || sending) return;
    const then = open.find((x) => x.id !== c.id);
    const here = location.hash;
    sending = true;
    const ok = await act("Mark reviewed", () => client.markReviewed(r.id), undefined, (err) => {
      if (!endsReview(err)) return;
      review = null;
      asked = ""; // so it is loaded again
    });
    sending = false;
    // stay on it when it was the last, as the decision is next, and on what the reader opened meanwhile
    if (ok && then && location.hash === here) {
      goTo(then);
      window.scrollTo(0, 0);
    }
    regainFocus(document.querySelector<HTMLElement>(".dock"));
  }

  let note = $state("");
  const goOn = (to: "sources" | "components") => {
    if (isOpen("update")) location.hash = href(to);
  };

  async function postpone() {
    const id = update?.id;
    if (id && (await act("Postpone the update", () => client.postponeUpdate(id, note.trim())))) {
      goOn("sources");
      say("Update postponed. Your config is unchanged.");
    }
  }

  async function discard() {
    const id = update?.id;
    if (id && (await act("Discard the update", () => client.discardUpdate(id)))) goOn("sources");
  }

  async function apply() {
    const u = update;
    if (!u) return;
    const reason = note.trim();
    const before = client.finished.run;
    await act(verb, () => client.applyUpdate(u.id, reason));
    const result = client.finished.run;
    if (!result || result === before) return;
    // the reason is the person's own text: hand it back when it was not kept
    const missing = result.report?.unrecorded ? ` The source history could not record this${reason ? ` or your reason: “${reason}”` : ""}.` : "";
    const report = { label: "View report", run: () => shell.openReport() };
    if (result.error) {
      const more = tellsMore(result.report);
      say(result.error.message + missing, true, more ? report : null);
      if (more) shell.openReport();
      return;
    }
    goOn("components");
    say(`${u.returning ? "The source is back at the earlier revision." : "Source updated."} Your runtimes are unchanged.${missing}`, !!missing, report);
  }

  /** Where a blocker is solved. The server's sentence names what it found. */
  function fix(reason: string): string {
    if (reason.includes("overrides it")) return "Change the installed name";
    if (reason.includes("list names it")) return "Change the selection";
    if (reason.includes("name collision")) return "Rename one of them";
    return "";
  }

  const changes: Record<UpdateComponent["change"], string> = { added: "New", changed: "Changed", removed: "Removed" };
  const standing: Record<UpdateComponent["approval"], string> = {
    "needs-review": "needs review", reviewed: "reviewed", approved: "approved before", refused: "cannot be approved", "not-needed": "nothing to review",
  };
</script>

<div class="page">
  <div class="head">
    <h1 class="t">{!update ? "Update a source" : update.returning ? `Return ${update.source.label} to an earlier revision` : `Update ${update.source.label}`}</h1>
    <a class="push" href={href("sources")}>Back to sources</a>
  </div>

  {#if !update}
    <div class="board pad">
      <p>No update is waiting for this source.</p>
      <p><a href={href("sources")}>See your sources</a></p>
    </div>
  {:else}
    <div class="about">
      {#each update.proposedPins as pin (pin.path)}
        {@const from = update.currentPins.find((p) => p.path === pin.path)?.sha}
        <p>{update.proposedPins.length > 1 ? `${pin.path}: from ` : "From "}<span class="mono t">{from || "no pin"}</span> to <span class="mono t">{pin.sha}</span></p>
      {/each}
      <p>{runtimes.length ? `Affects ${listed(runtimes)}.` : "No runtime selects what changes."}{update.pinOnly ? " Only the pin moves; no file changes." : ""}</p>
      {#if update.returning}
        <p class="t">This is the exact commit the source had before. What you approved then needs no new review. The ref stays {update.gitRef}, so the next check offers what it names.</p>
      {/if}
    </div>
    <div class="desk">
      <div class="queue">
        {#if update.components.length}
          <nav aria-label="Components in this update">
            <ol>
              {#each update.components as c (c.id)}
                <li data-testid="changed">
                  <svelte:element this={readable(c) ? "a" : "div"} use:onItem={c.id === current?.id} class="item" href={readable(c) ? href("update", source, c.id) : undefined} aria-current={c.id === current?.id ? "true" : undefined}
                    onclick={readable(c) ? (e: MouseEvent) => { e.preventDefault(); goTo(c); window.scrollTo(0, 0); } : undefined} role={readable(c) ? "link" : "note"}>
                    <span class="t">{c.name}</span>
                    <span class="steel small">{changes[c.change]} {typeName(c.type)}, {standing[c.approval]}</span>
                  </svelte:element>
                </li>
              {/each}
            </ol>
          </nav>
        {/if}

        {#each blockers as reason, i (i)}
          <p class="callout small t">{reason.startsWith("the ") ? capital(reason) : reason}{#if fix(reason)}. <a href={href("components")}>{fix(reason)}</a>{/if}</p>
        {/each}

        <div class="later">
          <label class="field small">Reason <span class="steel">Optional. The source history on this machine keeps it.</span>
            <textarea rows="2" maxlength="500" bind:value={note}></textarea>
          </label>
          <div class="row">
            {#if !samePin && !update.returning}<button class="compact" disabled={busy || update.stale} onclick={postpone}>Postpone</button>{/if}
            <button class="compact" disabled={busy} onclick={discard}>Discard</button>
          </div>
        </div>
      </div>

      {#if reading}
        {#key reading}<Reading {reading} {session} />{/key}
      {:else if update.stale}
        <p class="callout">Something in the config changed after this check, so what you see here can be wrong. A new check starts the review again.</p>
      {:else if failed}
        <div class="callout bad">
          <p>The review could not be loaded.</p>
          <p><button onclick={() => (asked = "")}>Load it again</button></p>
        </div>
      {:else if current}
        <p class="steel">Loading the review…</p>
      {:else}
        <p class="steel">{update.pinOnly ? "No file changes, so there is nothing to read." : "This update only removes components, so there is nothing to read."}</p>
      {/if}
    </div>
  {/if}
</div>

{#if update}
  <Dock {client} {view}>
    <p class="say" aria-live="polite">{progress}</p>
    <div class="do">
      {#if update.stale}
        <button class="primary" onclick={() => checkUpdates(client, session.sources.find((s) => s.name.ref === source))}>Check again</button>
      {:else if needs && reading && !reading.review.refused}
        <button class="primary" disabled={busy || !reading.settled} onclick={mark}>Mark reviewed</button>
      {:else if open[0] && open[0].id !== current?.id}
        <button class="primary" onclick={() => open[0] && goTo(open[0])}>Review next</button>
      {/if}
      <button class:primary={ready} disabled={busy || !ready} onclick={apply}>{verb}</button>
    </div>
  </Dock>
{:else}
  <Dock {client} {view} />
{/if}

<style>
  .about {
    display: grid;
    gap: 3px;
    margin: -8px 0 18px;
    color: var(--steel);
  }
  .queue .item {
    display: block;
    padding: 8px 12px;
  }
  .queue .item .t {
    display: block;
    font-weight: 500;
  }
  .later {
    display: grid;
    gap: 10px;
  }
  /* in one column the files come before the decision about them */
  @media (max-width: 900px) {
    .desk > .queue {
      display: contents;
    }
    .later {
      order: 1;
    }
  }
</style>
