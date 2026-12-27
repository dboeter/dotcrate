<script lang="ts">
  import type { Client } from "../api/client";
  import type { State } from "../api/types";
  import { changesOf, countOf } from "../lib/changes";
  import Dock from "../lib/Dock.svelte";
  import { groupFindings } from "../lib/findings";
  import { nextStep } from "../lib/next";
  import { act } from "../lib/notice.svelte";
  import { Rest } from "../lib/rest.svelte";
  import { href } from "../lib/route";
  import { checkNotes, errorCount, plural } from "../lib/session";
  import { useShell } from "../lib/shell";
  import { regainFocus } from "../lib/trap";
  import type { View } from "../lib/view";
  import AllFiles from "./AllFiles.svelte";
  import Changes from "./Changes.svelte";
  import Checks from "./Checks.svelte";

  // What the next install does, and the install itself.
  let { client, view, session, args }: { client: Client; view: View; session: State; args: string[] } = $props();

  const shell = useShell();
  const tab = $derived(args[0] === "checks" || args[0] === "files" ? args[0] : "changes");
  const step = $derived(nextStep(session));
  const changes = $derived(changesOf(session));
  const busy = $derived(!!view.job || view.startingJob);
  const errors = $derived(errorCount(session));

  // Install applies the plan the reader saw. Another tab or a file on disk
  // can bring a new one, and that one has to be shown before it installs.
  // The one that a run of this page leaves is the reader's own change.
  let seen = $state("");
  const see = () => (seen = client.state?.planDigest ?? "");
  $effect.pre(() => {
    void tab;
    void shell.applied;
    see();
  });
  const moved = $derived(seen !== session.planDigest);
  // longer than elsewhere: a slow double click must not install a plan nobody saw
  const rest = new Rest(500);

  function showPlan() {
    see();
    window.scrollTo(0, 0);
    regainFocus();
  }

  /** The reader asked for it, so the plan it brings is one they look at. */
  async function checkAgain() {
    if (await act("Check again", () => client.refresh(), "Read your config again.")) showPlan();
  }
</script>

<div class="page reading">
  <div class="head">
    <h1>Install</h1>
    <nav class="tabs" aria-label="Views of the install">
      <a href={href("install")} aria-current={tab === "changes" ? "page" : undefined}>Changes <span class="num">{countOf(changes)}</span></a>
      <a href={href("install", "checks")} aria-current={tab === "checks" ? "page" : undefined}>
        Checks {#if errors}<span class="num bad">{plural(errors, "error")}</span>{:else}<span class="num">{groupFindings(checkNotes(session)).length}</span>{/if}
      </a>
      <a href={href("install", "files")} aria-current={tab === "files" ? "page" : undefined}>All files <span class="num">{session.status.length}</span></a>
    </nav>
  </div>

  {#if tab === "checks"}
    <Checks {client} {view} {session} />
  {:else if tab === "files"}
    <AllFiles {client} {view} {session} runtime={args[1] ?? ""} />
  {:else}
    <Changes {client} {view} {session} {changes} onown={see} />
  {/if}
</div>

{#if (tab === "checks" && ["plan", "check"].includes(step.kind)) || (tab === "changes" && step.kind === "blocked")}
  <Dock {client} {view}>
    <p class="say bad">{step.text}</p>
    <div class="do"><button class="primary" disabled={busy} onclick={checkAgain}>Check again</button></div>
  </Dock>
{:else if tab === "changes" && ["install", "done"].includes(step.kind)}
  <Dock {client} {view}>
    {#if moved}
      <p class="say pending" aria-live="polite">The plan changed after you opened it.</p>
      <div class="do"><button class="primary" onclick={showPlan}>Show the new plan</button></div>
    {:else}
      <p class="say {step.tone}" aria-live="polite">{step.text}</p>
      <div class="do">
        <button {@attach rest.start} class:primary={step.kind === "install"} disabled={busy || !seen} aria-disabled={rest.on} onclick={() => rest.once(() => shell.run("install", seen))}>{step.kind === "install" ? "Install" : "Install again"}</button>
      </div>
    {/if}
  </Dock>
{:else}
  <Dock {client} {view} />
{/if}

<style>
  .head {
    gap: 4px 28px;
  }
</style>
