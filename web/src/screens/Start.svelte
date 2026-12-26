<script lang="ts">
  import { href } from "../lib/route";

  // A config without components: the two ways to get some.
  let { configDir }: { configDir: string } = $props();
</script>

<div class="ways">
  <section class="board pad">
    <h2>Use your own</h2>
    <p>Put your files in the config directory, then choose Refresh.</p>
    <p class="mono steel t">{configDir}</p>
    <dl>
      <dt>Skill</dt>
      <dd><code>skills/<i>name</i>/SKILL.md</code></dd>
      <dt>Agent definition</dt>
      <dd><code>agents/<i>name</i>.md</code></dd>
      <dt>Hook</dt>
      <dd><code>hooks/<i>name</i>/HOOK.md</code></dd>
    </dl>
    <p class="steel">Already have some in a runtime? <code>dotcrate import</code> in a terminal lists them and copies them here.</p>
  </section>
  <section class="board pad">
    <h2>Borrow from a repository</h2>
    <p>Pick single components from any Git repository. Each stays at the commit you saw, and needs your review before it installs.</p>
    <p><a href={href("add")}>Add a repository</a></p>
  </section>
</div>

<style>
  .ways {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 380px), 1fr));
    gap: 16px;
    align-items: start;
    max-width: 1080px;
    margin-top: 14px;
  }
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 4px 16px;
    margin: 4px 0;
  }
  dt {
    color: var(--steel);
  }
  dd {
    margin: 0;
  }
  i {
    color: var(--steel);
  }
</style>
