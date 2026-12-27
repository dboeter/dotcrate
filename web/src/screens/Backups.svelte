<script lang="ts">
  import type { Client } from "../api/client";
  import type { DiffResponse, Ref } from "../api/types";
  import Diff from "../lib/Diff.svelte";
  import Drawer from "../lib/Drawer.svelte";
  import { backupTime } from "../lib/history";
  import { act, say } from "../lib/notice.svelte";
  import { Rest } from "../lib/rest.svelte";
  import { href } from "../lib/route";
  import type { View } from "../lib/view";

  // The versions of one installed file that install and restore replaced.
  let { client, view, dest, onclose }: { client: Client; view: View; dest: Ref; onclose: () => void } = $props();

  const revision = $derived(view.shown);
  const busy = $derived(!!view.job);
  let list = $state.raw<Ref[] | null>(null);
  let failed = $state(false);
  // the file a restore replaces comes on top, where the button was
  const rest = new Rest();
  $effect(() => {
    void revision; // a restore keeps the file it replaces as one more
    if (busy) return;
    let late = false;
    void act("Read the backups", () => client.backups(dest), undefined, () => (failed = true)).then((b) => {
      if (!b || late) return;
      list = b.generations.toReversed();
      rest.start();
    });
    return () => (late = true);
  });

  let diff = $state.raw<{ of: string; d: DiffResponse } | null>(null);
  const shown = $derived(diff?.d.revision === view.shown ? diff : null);
  async function compare(gen: Ref) {
    if (shown?.of === gen.ref) {
      diff = null;
      return;
    }
    const d = await act("Compare", () => client.backupDiff(dest, gen));
    if (d && client.isShown(d.revision)) diff = { of: gen.ref, d };
  }

  async function restore(gen: Ref) {
    const r = await act("Restore", () => client.restore(dest, gen));
    if (r) say(r.changed ? `Restored the version of ${backupTime(gen.label)}.` : "The file already is that version.");
  }
</script>

<Drawer title="Backups" path={dest.label} {onclose}>
  {#if !list}
    <p class="steel">{failed ? "The backups could not be read." : "Reading the backups…"}</p>
  {:else if !list.length}
    <p>There are no backups of this file. Install keeps one each time it replaces the file.</p>
  {:else}
    <p>
      Restore puts one of these versions back in the runtime. Your config stays as it is, so the next install replaces the file again.
      To move a whole source back, use its history in <a href={href("sources")} onclick={onclose}>Sources</a>.
    </p>
    <ul>
      {#each list as g (g.ref)}
        <li>
          <div class="row">
            <span class="time num" title={g.label}>Replaced {backupTime(g.label)}</span>
            <button class="compact" aria-expanded={shown?.of === g.ref} onclick={() => compare(g)}>Compare</button>
            <button class="compact" disabled={busy} aria-disabled={rest.on} onclick={() => rest.once(() => restore(g))}>Restore</button>
          </div>
          {#if shown?.of === g.ref}<Diff files={shown.d.files} from="this backup" to="the file as it is installed now" bare />{/if}
        </li>
      {/each}
    </ul>
  {/if}
</Drawer>

<style>
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    padding: 9px 0;
    border-top: 1px solid var(--seam);
  }
  .time {
    flex: 1 1 200px;
  }
</style>
