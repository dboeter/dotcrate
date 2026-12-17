<script lang="ts">
  import { escape } from "./lib/escape";
  import { scrollable } from "./lib/scrollable";
  import type { Client } from "./api/client";
  import type { Verb } from "./api/types";
  import Drawer from "./lib/Drawer.svelte";
  import Icon from "./lib/Icon.svelte";
  import { act, dismiss, notice, pauseNotice, resumeNotice, say } from "./lib/notice.svelte";
  import Path from "./lib/Path.svelte";
  import Report from "./lib/Report.svelte";
  import { blockingErrors, driftedCount, filesIssueCount, primaryNeed, unapproved } from "./lib/session";
  import { regainFocus } from "./lib/trap";
  import { viewOf, type View } from "./lib/view";
  import InstallPreview from "./screens/InstallPreview.svelte";
  import Components from "./screens/Components.svelte";
  import Files from "./screens/Files.svelte";
  import Runtimes from "./screens/Runtimes.svelte";
  import Sources from "./screens/Sources.svelte";

  let { client }: { client: Client | null } = $props();

  const screens = [
    { id: "components", title: "Components" },
    { id: "sources", title: "Sources" },
    { id: "runtimes", title: "Runtimes" },
    { id: "files", title: "Files" },
  ] as const;
  type Screen = "review" | (typeof screens)[number]["id"];

  function screenOf(hash: string): Screen {
    const id = hash.replace(/^#/, "");
    if (id === "status" || id === "plan" || id === "files") return "files";
    if (id === "sources" || id === "add") return "sources";
    if (id === "runtimes") return "runtimes";
    if (id === "review") return "review";
    return "components";
  }

  let screen = $state<Screen>(screenOf(location.hash));
  let view = $state.raw<View | null>(null);
  let menuOpen = $state(false);
  let reportOpen = $state(false);
  let filesFor = $state("");
  let confirmingUninstall = $state(false);

  $effect(() => {
    const onHash = () => {
      screen = screenOf(location.hash);
      if (screen !== "files") filesFor = "";
      menuOpen = false;
      window.scrollTo(0, 0);
    };
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  });

  $effect(() => {
    if (!client) return;
    const c = client;
    view = viewOf(c);
    const off = c.subscribe(() => (view = viewOf(c)));
    void c.start();
    return off;
  });

  // Close the overflow menu on outside clicks.
  $effect(() => {
    if (!menuOpen) return;
    const onPointer = (e: PointerEvent) => {
      if (!(e.target as HTMLElement | null)?.closest(".more-wrap")) menuOpen = false;
    };
    window.addEventListener("pointerdown", onPointer);
    return () => window.removeEventListener("pointerdown", onPointer);
  });

  function closeMenu(returnFocus = false) {
    menuOpen = false;
    if (returnFocus) queueMicrotask(() => document.querySelector<HTMLElement>("button.more-btn")?.focus());
  }

  function focusFirstMenuItem(node: HTMLElement) {
    const items = [...node.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')];
    queueMicrotask(() => items[0]?.focus());
  }

  function onMenuKey(e: KeyboardEvent) {
    const menu = e.currentTarget as HTMLElement;
    const items = [...menu.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')];
    if (items.length === 0) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown") {
      e.preventDefault();
      items[(idx + 1) % items.length]?.focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      items[(idx - 1 + items.length) % items.length]?.focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      items[0]?.focus();
    } else if (e.key === "End") {
      e.preventDefault();
      items[items.length - 1]?.focus();
    } else if (e.key === "Tab") {
      menuOpen = false;
    }
  }

  const session = $derived(view?.state ?? null);
  const job = $derived(view?.job ?? null);
  const lastRun = $derived(view?.finished.run ?? null);

  const errCount = $derived(session ? blockingErrors(session) + (session.planError ? 1 : 0) : 0);
  const reviewCount = $derived(session ? unapproved(session) : 0);
  const drift = $derived(session ? driftedCount(session) : 0);
  const fileIssues = $derived(session ? filesIssueCount(session) : 0);
  const need = $derived(session ? primaryNeed(session) : null);
  const inSync = $derived(!!session && session.status.length > 0 && !need);

  const verbName: Record<Verb, string> = {
    "apply-update": "Update source",
    install: "Install",
    update: "Update",
    check: "Check",
    uninstall: "Uninstall",
  };

  let previewAt = $state(-1);
  function previewInstall() {
    previewAt = view?.shown ?? -1;
  }

  async function runVerb(verb: Verb, planDigest?: string) {
    if (!client) return;
    menuOpen = false;
    const label = verbName[verb];
    const before = client.finished.run;
    let failed = false;
    await act(label, () => client.run(verb, planDigest), undefined, () => (failed = true));
    if (failed) return;
    const fin = client.finished.run;
    if (!fin || fin === before) return;
    const openReport = { label: "View report", run: () => (reportOpen = true) };
    if (fin.error) {
      say(`${label} failed: ${fin.error.message}`, true, openReport);
      reportOpen = true;
    } else if (verb === "check") {
      say("Check finished.", false, openReport);
      reportOpen = true;
    } else if (verb === "install") {
      say("Installed.", false, openReport);
    } else if (verb === "uninstall") {
      say("Uninstalled.", false, openReport);
    } else if (verb === "update") {
      say("Sources updated.", false, openReport);
    }
  }

  function keepFiles() {
    confirmingUninstall = false;
    queueMicrotask(() => document.querySelector<HTMLElement>("button.more-btn")?.focus());
  }

  function focusOnShow(node: HTMLElement) {
    node.focus();
  }

  function jobLabel(kind?: string, verb?: string): string {
    const v = verb || kind;
    switch (v) {
      case "install":
        return "Installing";
      case "updates":
        return "Checking for updates";
      case "apply-update":
      case "update":
        return "Updating sources";
      case "check":
        return "Running checks";
      case "uninstall":
        return "Uninstalling";
      case "browse":
        return "Browsing repository";
      case "add":
        return "Adding components";
      case "vet":
        return "Loading review";
      default:
        return "Working";
    }
  }
</script>

{#if !client || view?.forbidden}
  <main class="locked">
    <h1>DotCrate</h1>
    <p>This tab is not authenticated. Press Enter in the terminal running dotcrate-ui and open the new launch URL.</p>
  </main>
{:else if view}
  <div class="app">
    <button class="skip" onclick={() => document.querySelector<HTMLElement>(".content")?.focus({ preventScroll: true })}>Skip to content</button>

    <header class="toolbar">
      <div class="toolbar-inner">
        <div class="brand-group">
          <svg class="mark" width="20" height="20" viewBox="0 0 22 22" aria-hidden="true">
            <rect class="crate" x="2" y="3" width="18" height="16" rx="2.5" />
            <path class="slat" d="M2 8.33h18M2 13.67h18" />
            <circle class="pip" cx="11" cy="11" r="2" />
          </svg>
          <span class="wordmark">DotCrate</span>
          {#if session}
            <span class="config-path"><Path label={session.configDir} prefixes={[{ path: session.home, short: "~" }]} /></span>
          {/if}
        </div>

        <nav class="nav segmented" aria-label="Sections">
          {#each screens as s (s.id)}
            {@const count = s.id === "components" ? reviewCount : s.id === "files" ? fileIssues : 0}
            <a
              href={"#" + s.id}
              class:active={(screen === "review" ? "components" : screen) === s.id}
              aria-current={(screen === "review" ? "components" : screen) === s.id ? "page" : undefined}
            >
              <span>{s.title}</span>
              {#if count > 0}
                <span class="badge num" class:warn={s.id === "components"} class:err={s.id === "files" && errCount > 0}>{count}</span>
              {/if}
            </a>
          {/each}
        </nav>

        <div class="bar-actions">
          {#if inSync}
            <span class="sync-note" title="All installed files match your config"><span class="dot ok-dot" aria-hidden="true"></span>In sync</span>
          {/if}
          <button
            class="icon-only"
            disabled={!!job}
            title="Reload config from disk"
            aria-label="Refresh"
            onclick={() => act("Refresh", () => client.refresh(), "Reloaded config.")}
          >
            <Icon name="refresh" />
          </button>

          <div class="more-wrap" use:escape={() => closeMenu(true)}>
            <button
              class="icon-only more-btn"
              aria-label="More actions"
              aria-haspopup="menu"
              aria-expanded={menuOpen}
              onclick={() => (menuOpen = !menuOpen)}
            >
              <Icon name="more" />
            </button>
            {#if menuOpen}
              <div class="menu" role="menu" tabindex="-1" use:focusFirstMenuItem onkeydown={onMenuKey}>
                <button role="menuitem" disabled={!lastRun} onclick={() => { menuOpen = false; reportOpen = true; }}>
                  Last run report
                </button>
                <button role="menuitem" disabled={!!job} onclick={() => runVerb("check")}>
                  Run checks
                </button>
                <div class="menu-sep" role="separator"></div>
                <button
                  role="menuitem"
                  class="menu-danger"
                  disabled={!!job}
                  onclick={() => { menuOpen = false; confirmingUninstall = true; }}
                >
                  Uninstall…
                </button>
              </div>
            {/if}
          </div>

          {#if need?.kind === "plan" || need?.kind === "check"}
            <a class="button-link danger" href="#files">Fix errors</a>
          {:else if need?.kind === "review"}
            <a class="button-link warn" href="#review">Review ({reviewCount})</a>
          {:else}
            <button class:primary={drift > 0} disabled={!!job || !session} onclick={previewInstall}>
              Preview install
            </button>
          {/if}
        </div>
      </div>
    </header>

    {#if view.closing}
      <div class="banner negative">dotcrate-ui is stopping. Start it again to continue.</div>
    {:else if view.offline}
      <div class="banner negative">Connection lost. Reconnecting…</div>
    {/if}

    {#if job}
      <div class="banner job" data-testid="job">
        <div class="banner-inner">
          <span class="spinner" aria-hidden="true"></span>
          <span class="job-text">
            <strong>{jobLabel(job.info?.kind, job.info?.verb)}…</strong>
            {#if job.progress.length > 0}<span class="t muted" data-testid="phase">{job.progress[job.progress.length - 1]}</span>{/if}
            {#if job.canceling}<span class="muted">Cancelling…</span>{/if}
          </span>
          {#if job.info?.cancellable && !job.canceling}
            <button class="small" onclick={() => client.cancel(job.jobId)}>Cancel</button>
          {/if}
        </div>
      </div>
    {/if}

    {#if notice.text}
      {#key notice.error}
        <div
          class="toast"
          class:negative={notice.error}
          role={notice.error ? "alert" : "status"}
          data-trap-extra
          onmouseenter={pauseNotice}
          onmouseleave={resumeNotice}
          onfocusin={pauseNotice}
          onfocusout={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node | null)) resumeNotice();
          }}
        >
          <span class="t line-scroll" data-testid="notice" use:scrollable={"Notice"}>{notice.text}</span>
          {#if notice.action}
            <button class="text small" onclick={() => { const fn = notice.action?.run; dismiss(); fn?.(); }}>{notice.action.label}</button>
          {/if}
          <button class="text small" onclick={() => { dismiss(); regainFocus(); }}>Dismiss</button>
        </div>
      {/key}
    {/if}

    <main class="content" class:with-notice={!!notice.text} tabindex="-1">
      {#if confirmingUninstall && !job}
        <div class="confirm" role="group" aria-label="Confirm uninstall" use:escape={keepFiles}>
          <span>Remove every file DotCrate installed? This cannot be cancelled.</span>
          <button class="danger-fill" onclick={() => { confirmingUninstall = false; regainFocus(); void runVerb("uninstall"); }}>Uninstall</button>
          <button class="text" use:focusOnShow onclick={keepFiles}>Cancel</button>
        </div>
      {/if}

      {#if !session}
        <p class="empty">Loading…</p>
      {:else if screen === "components" || screen === "review"}
        <Components {client} {view} {session} reviewing={screen === "review"} oninstall={previewInstall} onreport={() => (reportOpen = true)} />
      {:else if screen === "sources"}
        <Sources {client} {view} {session} onreport={() => (reportOpen = true)} />
      {:else if screen === "runtimes"}
        <Runtimes {client} {view} {session} onfiles={(name) => { filesFor = name; location.hash = "#files"; }} />
      {:else}
        <Files initialOwner={filesFor} {client} {view} {session} oninstall={previewInstall} />
      {/if}
    </main>
  </div>

  {#if session && view && previewAt === view.shown && !job}
    <InstallPreview {client} {session} onclose={() => previewAt = -1}
      install={(digest) => { previewAt = -1; void runVerb("install", digest); }} />
  {/if}
  {#if reportOpen && lastRun}
    <Drawer title="Run report" onclose={() => (reportOpen = false)}>
      <Report result={lastRun} {client} {view} />
    </Drawer>
  {/if}
{/if}

<style>
  .app {
    min-height: 100vh;
    display: flex;
    flex-direction: column;
  }

  .toolbar {
    position: sticky;
    top: 0;
    z-index: 20;
    background: var(--toolbar-bg);
    backdrop-filter: saturate(180%) blur(16px);
    border-bottom: 1px solid var(--border);
  }
  .toolbar-inner {
    max-width: 1180px;
    margin: 0 auto;
    min-height: var(--toolbar-h);
    padding: 8px 24px;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
    align-items: center;
    gap: 14px;
  }

  .brand-group {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .mark {
    flex: none;
  }
  .mark .crate {
    fill: var(--text);
  }
  .mark .slat {
    stroke: var(--bg);
    stroke-width: 1.25;
  }
  .mark .pip {
    fill: var(--bg);
  }
  .wordmark {
    font-weight: 600;
    font-size: 14.5px;
    letter-spacing: -0.01em;
    flex: none;
  }
  .config-path {
    color: var(--subtle);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding-left: 8px;
    border-left: 1px solid var(--border);
  }

  .nav {
    justify-self: center;
  }
  .badge {
    display: inline-grid;
    place-items: center;
    min-width: 16px;
    height: 16px;
    padding: 0 5px;
    border-radius: 999px;
    font-size: 11px;
    font-weight: 600;
    background: var(--badge-bg);
    color: var(--text);
  }
  .badge.warn {
    background: var(--pill-warning-bg);
    color: var(--pill-warning-ink);
  }
  .badge.err {
    background: var(--pill-negative-bg);
    color: var(--pill-negative-ink);
  }

  .bar-actions {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 6px;
  }
  .sync-note {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: var(--fs-small);
    color: var(--muted);
    margin-right: 4px;
    white-space: nowrap;
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex: none;
  }
  .ok-dot {
    background: var(--positive);
  }
  .icon-only {
    width: 30px;
    padding: 0;
    color: var(--muted);
  }
  .icon-only:hover:not(:disabled) {
    color: var(--text);
  }

  .more-wrap {
    position: relative;
  }
  .menu {
    position: absolute;
    top: calc(100% + 6px);
    right: 0;
    min-width: 168px;
    padding: 4px;
    background: var(--surface);
    border-radius: 9px;
    box-shadow: var(--shadow-pop);
    display: grid;
    gap: 1px;
    z-index: 25;
  }
  .menu button {
    height: 28px;
    padding: 0 10px;
    border: none;
    border-radius: 6px;
    background: transparent;
    box-shadow: none;
    justify-content: flex-start;
    font-size: 13px;
    font-weight: 400;
  }
  .menu button:hover:not(:disabled),
  .menu button:focus-visible:not(:disabled) {
    background: var(--accent);
    color: #fff;
    outline: none;
  }
  .menu button.menu-danger:not(:disabled) {
    color: var(--negative);
  }
  .menu button.menu-danger:hover:not(:disabled),
  .menu button.menu-danger:focus-visible:not(:disabled) {
    background: var(--negative);
    color: #fff;
  }
  .menu-sep {
    height: 1px;
    background: var(--rule);
    margin: 4px 6px;
  }

  .banner {
    border-bottom: 1px solid var(--border);
    background: var(--surface);
    font-size: 13px;
  }
  .banner.negative {
    background: var(--pill-negative-bg);
    color: var(--pill-negative-ink);
    padding: 8px 24px;
    text-align: center;
  }
  .banner.job {
    background: var(--job-bg);
    color: var(--text);
  }
  .banner-inner {
    max-width: 1180px;
    margin: 0 auto;
    padding: 8px 24px;
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .job-text {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: baseline;
    gap: 8px;
    flex-wrap: wrap;
  }

  .content {
    width: 100%;
    max-width: 1180px;
    margin: 0 auto;
    padding: 24px 24px 56px;
    flex: 1;
  }
  .content:focus {
    outline: none;
  }
  .content.with-notice {
    padding-bottom: 96px;
  }

  .toast {
    position: fixed;
    right: 20px;
    bottom: 20px;
    z-index: 45;
    max-width: min(520px, calc(100vw - 32px));
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 9px 12px 9px 14px;
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    box-shadow: var(--shadow-toast);
    font-size: 13px;
  }
  .toast.negative {
    background: var(--toast-err-bg);
    border-color: var(--toast-err-border);
    color: var(--pill-negative-ink);
  }
  .toast .t {
    flex: 1;
    min-width: 0;
    overflow-x: auto;
  }

  .skip {
    position: fixed;
    left: 8px;
    top: 8px;
    z-index: 50;
    transform: translateY(-200%);
  }
  .skip:focus {
    transform: none;
  }

  .spinner {
    width: 13px;
    height: 13px;
    border-radius: 50%;
    border: 2px solid var(--accent);
    border-right-color: transparent;
    animation: spin 0.85s linear infinite;
    flex: none;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .spinner {
      animation: none;
    }
  }

  .locked {
    max-width: 38em;
    margin: 14vh auto;
    padding: 0 20px;
    display: grid;
    gap: 10px;
  }

  @media (max-width: 960px) {
    .config-path,
    .sync-note {
      display: none;
    }
  }

  @media (max-width: 720px) {
    .toolbar-inner {
      grid-template-columns: auto 1fr;
      padding: 8px 14px;
      gap: 8px;
    }
    .nav {
      grid-column: 1 / -1;
      order: 3;
      justify-self: stretch;
      display: grid;
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }
    .nav a {
      justify-content: center;
      padding: 0 6px;
    }
    .content {
      padding: 18px 14px 48px;
    }
    .banner-inner {
      padding: 8px 14px;
    }
    .toast {
      right: 12px;
      left: 12px;
      bottom: 12px;
      max-width: none;
    }
  }
</style>
