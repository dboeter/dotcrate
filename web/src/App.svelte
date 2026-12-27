<script lang="ts">
  import { tick } from "svelte";
  import type { Client } from "./api/client";
  import type { Verb } from "./api/types";
  import { AddDraft } from "./lib/adddraft.svelte";
  import { changesOf, countOf, stopping } from "./lib/changes";
  import Dock from "./lib/Dock.svelte";
  import Drawer from "./lib/Drawer.svelte";
  import { heightAs } from "./lib/height";
  import Icon from "./lib/Icon.svelte";
  import { tellsMore, verbName } from "./lib/jobs";
  import { LibraryView } from "./lib/libraryview.svelte";
  import Menu from "./lib/Menu.svelte";
  import { act, dismiss, notice, pauseNotice, resumeNotice, say } from "./lib/notice.svelte";
  import Path from "./lib/Path.svelte";
  import Report from "./lib/Report.svelte";
  import { href, parseRoute, type Route, type Screen } from "./lib/route";
  import { errorCount, shortPaths, unapproved } from "./lib/session";
  import { provideShell } from "./lib/shell";
  import { regainDock, regainFocus } from "./lib/trap";
  import { checkUpdates } from "./lib/updates";
  import { viewOf, type View } from "./lib/view";
  import AddScreen from "./screens/AddScreen.svelte";
  import Components from "./screens/Components.svelte";
  import InstallScreen from "./screens/InstallScreen.svelte";
  import ReviewScreen from "./screens/ReviewScreen.svelte";
  import Runtimes from "./screens/Runtimes.svelte";
  import Sources from "./screens/Sources.svelte";
  import UpdateScreen from "./screens/UpdateScreen.svelte";

  let { client }: { client: Client | null } = $props();

  /** Filters, open details and place in the list: they outlive the screen. */
  const library = new LibraryView();
  const draft = new AddDraft();
  let route = $state.raw(arrive());
  let view = $state.raw<View | null>(null);
  let reportOpen = $state(false);
  let uninstalling = $state(false);
  let applied = $state(0);

  /** Reads the address. A component in it opens once: the address does not hold the details open. */
  function arrive(): Route {
    const to = parseRoute(location.hash);
    library.sought = (to.screen === "components" && to.args[0]) || "";
    if (!library.sought) return to;
    library.open = library.sought;
    history.replaceState(null, "", href("components"));
    return { screen: "components", args: [] };
  }

  const session = $derived(view?.state ?? null);
  const job = $derived(view?.job ?? null);
  const lastRun = $derived(view?.finished.run ?? null);

  // the section a screen belongs to
  const sectionOf: Record<Screen, Screen> = {
    components: "components", review: "components",
    sources: "sources", update: "sources", add: "sources",
    runtimes: "runtimes", install: "install",
  };
  const sections = $derived.by<{ screen: Screen; title: string; count: number; means: string; bad: boolean }[]>(() => {
    if (!session) return [];
    const reviews = unapproved(session);
    const updates = session.updates.filter((u) => u.result === "available" && !u.postponed).length;
    const errors = errorCount(session) + stopping(changesOf(session));
    const changes = countOf(changesOf(session));
    return [
      { screen: "components", title: "Components", count: reviews, means: `${reviews === 1 ? "needs" : "need"} review`, bad: false },
      { screen: "sources", title: "Sources", count: updates, means: updates === 1 ? "update" : "updates", bad: false },
      { screen: "runtimes", title: "Runtimes", count: 0, means: "", bad: false },
      errors
        ? { screen: "install", title: "Install", count: errors, means: errors === 1 ? "error" : "errors", bad: true }
        : { screen: "install", title: "Install", count: changes, means: changes === 1 ? "change" : "changes", bad: false },
    ];
  });

  $effect(() => {
    // the address changes the page in place, so its place is ours to keep
    history.scrollRestoration = "manual";
    const onHash = async () => {
      if (route.screen === "components") library.scroll = window.scrollY;
      const from = route.screen;
      route = arrive();
      const sought = library.sought;
      if (route.screen === from) return;
      uninstalling = false;
      await tick();
      // the list goes to the row an address asked for by itself
      if (!sought) window.scrollTo(0, route.screen === "components" ? library.scroll : 0);
      regainFocus();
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

  async function run(verb: Verb, planDigest?: string): Promise<void> {
    if (!client) return;
    const label = verbName[verb];
    const before = client.finished.run;
    let failed = false;
    await act(label, () => client.run(verb, planDigest), undefined, () => (failed = true));
    regainDock();
    const result = client.finished.run;
    if (failed || !result || result === before) return;
    const report = { label: "View report", run: () => (reportOpen = true) };
    if (result.error?.code === "plan_changed") {
      // nothing ran, so there is no report: the new plan is what to look at
      say("Nothing was installed, because the plan changed after you opened it.", true);
      return;
    }
    if (verb !== "check") applied++;
    if (result.error) {
      const more = tellsMore(result.report);
      say(`${label} failed: ${result.error.message}`, true, more ? report : null);
      reportOpen = more;
      return;
    }
    if (verb === "check") reportOpen = true;
    const done: Record<Verb, string> = {
      install: "Installed.", uninstall: "Uninstalled.", check: "Check finished.", update: "Sources updated.", "apply-update": "Source updated.",
    };
    say(done[verb], false, verb === "check" ? null : report);
  }

  provideShell({
    run,
    get applied() {
      return applied;
    },
    openReport: () => (reportOpen = true),
    get uninstalling() {
      return uninstalling;
    },
    answerUninstall: (yes) => {
      uninstalling = false;
      regainFocus();
      if (yes) void run("uninstall");
    },
  });
</script>

{#if !client || view?.forbidden}
  <main class="locked">
    <h1>DotCrate</h1>
    <p>This tab has no access. Press Enter in the terminal that runs dotcrate-ui, then open the new link it prints.</p>
  </main>
{:else if view}
  <div class="app">
    <button class="skip" onclick={() => document.querySelector<HTMLElement>(".content")?.focus({ preventScroll: true })}>Skip to content</button>

    <header class="rail navy" use:heightAs={"--rail-h"}>
      <div class="rail-in">
        <a class="brand" href={href("components")} aria-label="DotCrate, components">
          <svg width="24" height="22" viewBox="0 0 24 22" aria-hidden="true">
            <rect class="box" x="1" y="1" width="22" height="20" rx="2" />
            <path class="slat" d="M1 7.7h22M1 14.3h22" />
            <circle class="pip" cx="12" cy="11" r="3.4" />
          </svg>
          <span class="stencil">DotCrate</span>
        </a>
        <nav aria-label="Sections">
          {#each sections as s (s.screen)}
            <a href={href(s.screen)} aria-current={sectionOf[route.screen] === s.screen ? "page" : undefined}>
              {s.title}
              {#if s.count}<span class="count num" class:bad={s.bad}>{s.count}<span class="visually-hidden">{` ${s.means}`}</span></span>{/if}
            </a>
          {/each}
        </nav>
        <div class="side">
          {#if session}<span class="config"><Path label={session.configDir} prefixes={shortPaths(session).slice(1)} /></span>{/if}
          <button class="icon" disabled={!!job} title="Read the config from disk again" aria-label="Refresh" onclick={() => act("Refresh", () => client.refresh(), "Reloaded the config.")}>
            <Icon name="refresh" />
          </button>
          <Menu
            label="More actions"
            class="icon"
            items={[
              { label: "Last run report", disabled: !lastRun, run: () => (reportOpen = true) },
              { label: "Run checks", disabled: !!job, run: () => void run("check") },
              { label: "Check for updates", disabled: !!job || !session?.sources.length, run: () => void checkUpdates(client) },
              null,
              { label: "Uninstall…", danger: true, disabled: !!job, run: () => (uninstalling = true) },
            ]}><Icon name="more" /></Menu>
        </div>
      </div>
    </header>

    <main class="content" tabindex="-1">
      <button class="skip" onclick={() => document.querySelector<HTMLElement>(".dock")?.focus({ preventScroll: true })}>Skip to the next step</button>
      {#if !session}
        <p class="empty">{job ? "Your config shows here when the running task ends." : "Reading your config…"}</p>
        <Dock {client} {view} />
      {:else if route.screen === "components"}
        <Components {client} {view} {session} {library} />
      {:else if route.screen === "review"}
        <ReviewScreen {client} {view} {session} wanted={route.args[0] ?? ""} />
      {:else if route.screen === "install"}
        <InstallScreen {client} {view} {session} args={route.args} />
      {:else if route.screen === "sources"}
        <Sources {client} {view} {session} />
      {:else if route.screen === "update"}
        <UpdateScreen {client} {view} {session} source={route.args[0] ?? ""} wanted={route.args[1] ?? ""} />
      {:else if route.screen === "add"}
        <AddScreen {client} {view} {library} {draft} />
      {:else}
        <Runtimes {client} {view} {session} {library} />
      {/if}
    </main>

    {#if notice.text}
      {#key notice.error}
        <div
          class="toast"
          class:bad={notice.error}
          role={notice.error ? "alert" : "status"}
          data-trap-extra
          onmouseenter={pauseNotice}
          onmouseleave={resumeNotice}
          onfocusin={pauseNotice}
          onfocusout={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node | null)) resumeNotice();
          }}
        >
          <p class="t" data-testid="notice">{notice.text}</p>
          {#if notice.action}
            <button class="plain" onclick={() => { const go = notice.action?.run; dismiss(); go?.(); }}>{notice.action.label}</button>
          {/if}
          <button class="icon" aria-label="Dismiss" onclick={() => { dismiss(); regainFocus(); }}><Icon name="close" /></button>
        </div>
      {/key}
    {/if}
  </div>

  {#if reportOpen && lastRun}
    <Drawer title="Run report" onclose={() => (reportOpen = false)}>
      <Report result={lastRun} {client} {view} />
    </Drawer>
  {/if}
{/if}

<style>
  .app {
    min-height: 100vh;
    min-height: 100dvh;
    display: flex;
    flex-direction: column;
  }
  .content {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .content:focus {
    outline: none;
  }

  .rail {
    position: sticky;
    top: 0;
    z-index: 20;
  }
  .rail-in {
    max-width: 1560px;
    min-height: 48px;
    margin: 0 auto;
    padding: 0 var(--gutter);
    display: flex;
    align-items: stretch;
    gap: 34px;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 9px;
    color: inherit;
    text-decoration: none;
  }
  .brand .stencil {
    font-size: 23px;
  }
  .box {
    fill: none;
    stroke: var(--rail-ink);
    stroke-width: 2;
  }
  .slat {
    stroke: var(--rail-ink);
    stroke-width: 1.5;
  }
  .pip {
    fill: var(--load);
    stroke: var(--rail);
    stroke-width: 1.5;
  }

  nav {
    display: flex;
    gap: 24px;
  }
  nav a {
    display: flex;
    align-items: center;
    gap: 7px;
    border-block: 3px solid transparent;
    color: var(--rail-steel);
    font-weight: 500;
    text-decoration: none;
  }
  nav a:hover {
    color: var(--rail-ink);
  }
  nav a[aria-current] {
    border-bottom-color: var(--rail-ink);
    color: var(--rail-ink);
  }
  .count {
    min-width: 20px;
    padding: 0 6px;
    border-radius: 10px;
    background: var(--rail-raised);
    color: var(--rail-ink);
    font-size: 13px;
    line-height: 20px;
    text-align: center;
  }
  .count.bad {
    background: var(--rail-bad);
    color: var(--rail);
    font-weight: 600;
  }

  .side {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 4px;
  }
  .side > :global(:not(.config)) {
    flex: none;
  }
  /* one line of a long path; its tooltip holds the rest */
  .config {
    min-width: 0;
    margin-right: 10px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--rail-steel);
  }
  .config > :global(.path) {
    white-space: pre;
  }

  .toast {
    position: fixed;
    right: 16px;
    bottom: calc(var(--dock-h) + 12px);
    z-index: 45;
    width: max-content;
    max-width: min(560px, calc(100vw - 32px));
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 6px 6px 6px 16px;
    border: 1px solid var(--edge);
    border-radius: var(--round);
    background: var(--board);
    box-shadow: 0 6px 18px rgb(11 29 51 / 0.22);
  }
  .toast.bad {
    border-color: var(--bad);
    color: inherit;
  }
  .toast .t {
    flex: 1;
    max-height: 40vh;
    overflow-y: auto;
  }
  .toast button {
    flex: none;
  }

  .skip {
    position: fixed;
    left: 8px;
    top: 8px;
    z-index: 50;
    transform: translateY(-300%);
  }
  .skip:focus {
    transform: none;
  }

  .locked {
    max-width: 38em;
    margin: 14vh auto;
    padding: 0 20px;
    display: grid;
    gap: 10px;
  }

  @media (max-width: 1000px) {
    .config {
      display: none;
    }
  }
  @media (max-width: 720px) {
    .rail-in {
      flex-wrap: wrap;
      gap: 0 12px;
      padding-top: 4px;
    }
    nav {
      order: 3;
      flex-basis: 100%;
      justify-content: space-between;
      gap: 8px;
    }
    /* a count goes below its link when the four do not fit side by side */
    nav a {
      flex-wrap: wrap;
      align-content: flex-start;
      justify-content: center;
      gap: 0 7px;
      padding: 5px 0;
      border-top: none;
    }
    .toast {
      left: 12px;
      right: 12px;
      width: auto;
      max-width: none;
    }
  }
</style>
