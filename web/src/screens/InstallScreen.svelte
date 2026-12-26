<script lang="ts">
  import { untrack } from "svelte";
  import type { Client } from "../api/client";
  import type { State } from "../api/types";
  import { changesOf } from "../lib/changes";
  import Dock from "../lib/Dock.svelte";
  import { groupFindings } from "../lib/findings";
  import type { LibraryView } from "../lib/libraryview.svelte";
  import { nextStep } from "../lib/next";
  import { act } from "../lib/notice.svelte";
  import { href } from "../lib/route";
  import { checkNotes, errorCount, plural } from "../lib/session";
  import { useShell } from "../lib/shell";
  import type { View } from "../lib/view";
  import AllFiles from "./AllFiles.svelte";
  import Changes from "./Changes.svelte";
  import Checks from "./Checks.svelte";

  // What the next install does, and the install itself.
  let { client, view, session, library, args }: { client: Client; view: View; session: State; library: LibraryView; args: string[] } = $props();

  const shell = useShell();
  const tab = $derived(args[0] === "checks" || args[0] === "files" ? args[0] : "changes");
  const step = $derived(nextStep(session));
  const changes = $derived(changesOf(session));
  const busy = $derived(!!view.job || view.startingJob);
  const errors = $derived(errorCount(session));

  // Install applies the plan the reader saw. Another tab or a file on disk
  // can bring a new one, and that one has to be shown before it installs.
  let seen = $state("");
  $effect.pre(() => {
    void tab;
    seen = untrack(() => session.planDigest);
  });
  const moved = $derived(seen !== session.planDigest);
  const see = () => (seen = client.state?.planDigest ?? "");

  /** A double click on the button that shows the plan is not a click on Install. */
  let settling = $state(false);
  function showPlan() {
    see();
    window.scrollTo(0, 0);
    settling = true;
    setTimeout(() => (settling = false), 500);
  }

  /** The reader asked for it, so the plan it brings is one they look at. */
  async function checkAgain() {
    if (await act("Check again", () => client.refresh(), "Read your config again.")) showPlan();
  }

  async function install() {
    // what a run leaves behind is the reader's own change, also when it failed halfway
    if ((await shell.run("install", seen)) !== "refused") see();
  }
</script>

<div class="page reading">
  <div class="head">
    <h1>Install</h1>
    <nav class="tabs" aria-label="Views of the install">
      <a href={href("install")} aria-current={tab === "changes" ? "page" : undefined}>Changes <span class="num">{changes.length}</span></a>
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
    <Changes {client} {view} {session} {changes} {library} onown={see} />
  {/if}
</div>

{#if (tab === "checks" && ["plan", "check"].includes(step.kind)) || (tab === "changes" && step.kind === "blocked")}
  <Dock {client} {view}>
    <p class="say bad">{step.text}</p>
    <div class="do"><button class="primary" disabled={busy} onclick={checkAgain}>Check again</button></div>
  </Dock>
{:else if tab === "changes" && ["install", "choose", "done"].includes(step.kind)}
  <Dock {client} {view}>
    {#if moved}
      <p class="say pending" aria-live="polite">The plan changed after you opened it.</p>
      <div class="do"><button class="primary" onclick={showPlan}>Show the new plan</button></div>
    {:else}
      <p class="say {step.tone}" aria-live="polite">{step.text}</p>
      <div class="do">
        {#if step.kind === "choose"}
          <a class="button primary" href={href("components")}>Choose components</a>
        {:else}
          <button class:primary={step.kind === "install"} disabled={busy || settling || !seen} onclick={install}>{step.kind === "install" ? "Install" : "Install again"}</button>
        {/if}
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
