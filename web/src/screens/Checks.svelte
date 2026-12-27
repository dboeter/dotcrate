<script lang="ts">
  import type { Client } from "../api/client";
  import type { Ref, State } from "../api/types";
  import Findings from "../lib/Findings.svelte";
  import { act, say } from "../lib/notice.svelte";
  import { Rest } from "../lib/rest.svelte";
  import { checkNotes, componentAt, goneOverrides, planProblem, shortPaths } from "../lib/session";
  import { regainFocus } from "../lib/trap";
  import type { View } from "../lib/view";

  // What the checks say about the config. Errors block an install,
  // warnings never do.
  let { client, view, session }: { client: Client; view: View; session: State } = $props();

  const notes = $derived(checkNotes(session));
  const gone = $derived(goneOverrides(session));
  const blocking = $derived(notes.filter((f) => f.level === "error" && !f.unselected).length);
  const problem = $derived(planProblem(session));

  // the next name moves up to the place of the one that was removed
  const rest = new Rest();
  async function drop(key: Ref) {
    if (await act("Remove the name", () => client.setOverride(key, ""))) say(`Removed the name for ${key.label}.`);
    regainFocus();
  }
</script>

{#if problem}
  <section class="callout bad">
    <h2>Your config has an error</h2>
    <pre>{problem}</pre>
  </section>
{/if}

{#if gone.length}
  <section class="board pad">
    <h2>Names for components that are gone</h2>
    <p class="steel"><code>install.yml</code> gives these components another installed name, but your config no longer has them. That blocks install.</p>
    <ul>
      {#each gone as o (o.key.ref)}
        <li class="row">
          <span class="t what"><strong>{o.key.label}</strong> installs as {o.installed}</span>
          <button class="compact" disabled={!!view.job} aria-disabled={rest.on} onclick={() => rest.once(() => drop(o.key))}>Remove</button>
        </li>
      {/each}
    </ul>
  </section>
{/if}

{#if notes.length || !session.planError}
  <section class="board pad">
    {#if notes.length}<p class="steel">{blocking ? `Fix ${blocking === 1 ? "this error" : "these errors"} in your config, then check again.` : "Nothing in this list blocks an install."}</p>{/if}
    <Findings findings={notes} prefixes={shortPaths(session)} componentOf={(path) => componentAt(session, path)} />
  </section>
{/if}

<style>
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    margin-bottom: 16px;
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    padding: 7px 0;
    border-top: 1px solid var(--seam);
  }
  .what {
    flex: 1 1 260px;
  }
</style>
