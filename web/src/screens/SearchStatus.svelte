<script lang="ts">
  import type { State } from "../api/types";
  import { skippedText } from "../lib/library";
  import type { LibrarySearch } from "../lib/search.svelte";
  import { plural } from "../lib/session";

  // How far the search is and what its answer can miss.
  let { search, session, shown, hidden, waiting, onshowall }: {
    search: LibrarySearch;
    session: State;
    /** Components on screen, and those the search found but a filter hides. */
    shown: number;
    hidden: number;
    /** A job runs, which a search has to wait for. */
    waiting: boolean;
    onshowall: () => void;
  } = $props();

  const result = $derived(search.result);
  const skipped = $derived(result ? skippedText(result.skipped) : "");
  const unlisted = $derived(result?.hits.filter((h) => !session.components.some((c) => c.id === h.id)).length ?? 0);
</script>

<div class="status small" data-testid="search-status">
  <div role="status">
    <p>
      {#if search.pending}
        {waiting ? "The files are searched when the running task ends." : "Searching the files…"}
      {:else if result}
        {plural(shown, "component matches", "components match")}.
      {/if}
    </p>
    {#if result?.truncated}
      <p>The search reached a limit, so matches can be missing. Search for a longer or rarer text to see the rest.</p>
    {/if}
    {#if skipped}<p>{skipped}</p>{/if}
    {#if unlisted}<p>{plural(unlisted, "matching component is", "matching components are")} new on disk. Use Refresh to list {unlisted === 1 ? "it" : "them"}.</p>{/if}
  </div>
  {#if search.error}
    <p class="bad" role="alert">The files could not be searched: <span class="t">{search.error}</span> <button class="plain" onclick={() => search.retry()}>Try again</button></p>
  {/if}
  {#if hidden > 0}
    <p>{plural(hidden, "more match is", "more matches are")} hidden by the filters. <button class="plain" onclick={onshowall}>Show all matches</button></p>
  {/if}
</div>

<style>
  .status {
    margin-bottom: 10px;
    color: var(--steel);
  }
  .bad {
    color: var(--bad);
  }
  button {
    font-size: inherit;
  }
</style>
