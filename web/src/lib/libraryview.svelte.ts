import type { ComponentType } from "../api/types";
import type { LibrarySearch } from "./search.svelte";

/** Which components the list keeps, beside the filters on where they come from and go to. */
export type Show = "" | "review" | "refused" | "update" | "change" | "unused";

/**
 * What the Components screen remembers while another screen is open: the
 * filters, the open details and the place in the list.
 */
export class LibraryView {
  query = $state("");
  type = $state<ComponentType>("");
  show = $state<Show>("");
  runtime = $state("");
  origin = $state("");
  tag = $state("");
  /** The component whose details are open. */
  open = $state("");
  /** The one an address asked for, until its row was brought into sight. */
  sought = $state("");
  /** Whether runtimes that nothing uses have a column too. */
  idle = $state(false);
  /** The runtimes that had a column on this visit: one keeps it when a click empties it. */
  kept = $state.raw<string[]>([]);
  /** Its answer stays, so the list has its height back at once. */
  search: LibrarySearch | null = null;
  scroll = 0;

  /** Clears every filter but the search text. */
  clear(): void {
    this.type = this.runtime = this.origin = this.tag = "";
    this.show = "";
  }

  /** Clears the search text too, so that the list holds every component. */
  clearAll(): void {
    this.clear();
    this.query = "";
  }
}
