/** What a person filled in on the Add screen. It outlives the screen, as the offer of the repository does. */
export class AddDraft {
  url = $state("");
  gitRef = $state("");
  name = $state("");
  filter = $state("");
  picked = $state.raw<string[]>([]);
  /** The answer of the server that the picks belong to. */
  from = $state("");
  /** Whether the last add failed: its report shows until the next look at a repository. */
  failed = $state(false);

  /** Picks these, or puts them back. The other picks stay, also those a filter hides. */
  pick(refs: string[], on: boolean): void {
    const others = this.picked.filter((p) => !refs.includes(p));
    this.picked = on ? [...others, ...refs] : others;
  }
}
