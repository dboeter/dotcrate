/** What a person filled in on the Add screen. It outlives the screen, as the offer of the repository does. */
export class AddDraft {
  url = $state("");
  gitRef = $state("");
  name = $state("");
  filter = $state("");
  picked = $state.raw<string[]>([]);
  /** The answer of the server that the picks belong to. */
  from = $state("");
}
