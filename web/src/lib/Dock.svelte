<script lang="ts">
  import type { Snippet } from "svelte";
  import type { Client } from "../api/client";
  import { heightAs } from "./height";
  import { jobLabel } from "./jobs";
  import { nextStep } from "./next";
  import { act } from "./notice.svelte";
  import { href } from "./route";
  import { useShell } from "./shell";
  import { regainDock } from "./trap";
  import type { View } from "./view";

  // The fixed place at the foot of every screen. It says what comes next
  // and holds the button for it. A screen with a decision of its own (a
  // review, an install) gives the content; a running job, a lost server
  // and the uninstall question come before that.
  let { client, view, children }: { client: Client; view: View; children?: Snippet } = $props();

  const shell = useShell();
  const job = $derived(view.job);
  const phase = $derived(job?.progress.at(-1) ?? "");
  const step = $derived(view.state ? nextStep(view.state) : null);

  async function reconnect(): Promise<void> {
    await act("Connecting", () => client.reconnect(), "Connected again.");
    regainDock();
  }

  const focusOnShow = (node: HTMLElement) => node.focus();
</script>

<section class="dock navy" aria-label="Next step" tabindex="-1" use:heightAs={"--dock-h"}>
  <div class="inner">
    {#if view.closing}
      <p class="say bad">dotcrate-ui is stopping. Start it again to continue.</p>
    {:else if view.offline}
      <p class="say bad" role="status">dotcrate-ui does not answer. If it stopped, start it again and open the new link it prints.</p>
      <div class="do">
        <button onclick={reconnect}>Try again</button>
      </div>
    {:else if job}
      <div class="say job" data-testid="job">
        <span class="spin" aria-hidden="true"></span>
        <p role="status">
          {jobLabel(job.info) + (phase ? " " : "")}{#if phase}<span class="phase t" data-testid="phase">{phase}</span>{/if}
        </p>
        {#if job.canceling}
          <span class="aside">Cancelling…</span>
        {:else if job.info?.cancellable}
          <button onclick={() => client.cancel(job.jobId)}>Cancel</button>
        {/if}
      </div>
    {:else if shell.uninstalling}
      <div class="ask" role="group" aria-label="Confirm uninstall">
        <p class="say">Remove every file DotCrate installed? This cannot be cancelled.</p>
        <div class="do">
          <button use:focusOnShow onclick={() => shell.answerUninstall(false)} onkeydown={(e) => e.key === "Escape" && shell.answerUninstall(false)}>Cancel</button>
          <button class="stop" onclick={() => shell.answerUninstall(true)}>Uninstall</button>
        </div>
      </div>
    {:else if children}
      {@render children()}
    {:else if step}
      <p class="say {step.tone}" aria-live="polite">{step.text}</p>
      <div class="do">
        {#if step.kind === "unsaved"}
          <button class="primary" onclick={() => act("Refresh", () => client.refresh(), "Reloaded the config.")}>Reload the config</button>
        {:else if step.kind === "plan" || step.kind === "check"}
          <a class="button primary" href={href("install", "checks")}>{step.count === 1 ? "See the error" : "See the errors"}</a>
        {:else if step.kind === "blocked"}
          <a class="button primary" href={href("install")}>{step.count === 1 ? "See the file" : "See the files"}</a>
        {:else if step.kind === "review"}
          <a class="button primary" href={href("review")}>Review {step.count}</a>
        {:else if step.kind === "start"}
          <a class="button primary" href={href("add")}>Add a repository</a>
        {:else if step.kind === "choose"}
          <a class="button primary" href={href("components")}>Choose components</a>
        {:else}
          <a class="button" class:primary={step.kind === "install"} href={href("install")}>Preview install</a>
        {/if}
      </div>
    {/if}
  </div>
</section>

<style>
  .dock {
    position: sticky;
    bottom: 0;
    z-index: 15;
    margin-top: auto;
  }
  .dock:focus {
    outline: none;
  }
  .inner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 20px;
    max-width: 1560px;
    min-height: 60px;
    margin: 0 auto;
    padding: 10px var(--gutter);
  }
  .inner :global(.say) {
    flex: 1 1 320px;
    min-width: 0;
    font-weight: 500;
    overflow-wrap: anywhere;
  }
  .inner :global(.aside) {
    font-weight: 400;
    color: var(--rail-steel);
  }
  .inner :global(.say .aside) {
    margin-left: 8px;
  }
  .inner :global(.do) {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    margin-left: auto;
  }
  .ask {
    display: contents;
  }
  .inner :global(.bad) {
    color: var(--rail-bad);
  }
  /* what waits is marked in the colour of the slots that wait */
  .inner :global(.pending)::before,
  .inner :global(.good)::before {
    content: "";
    display: inline-block;
    width: 9px;
    height: 9px;
    margin-right: 9px;
    border-radius: 50%;
    background: var(--load);
  }
  .inner :global(.good) {
    color: inherit;
  }
  .inner :global(.good)::before {
    background: var(--rail-steel);
  }
  .job {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .job p {
    flex: 1;
  }
  .phase {
    font-weight: 400;
    color: var(--rail-steel);
  }
  .stop {
    border-color: var(--rail-bad) !important;
    background: var(--rail-bad) !important;
    color: var(--rail) !important;
    font-weight: 600;
  }
  .spin {
    flex: none;
    width: 16px;
    height: 16px;
    border: 2px solid var(--rail-steel);
    border-right-color: transparent;
    border-radius: 50%;
    animation: turn 0.9s linear infinite;
  }
  @keyframes turn {
    to {
      transform: rotate(360deg);
    }
  }
  @media (max-width: 720px) {
    .inner {
      min-height: 0;
    }
  }
</style>
