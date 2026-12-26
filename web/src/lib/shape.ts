/** What the grid has room for beside the names and the slots: all of it, no origin, no description either, or no table but a card per component. */
export type Shape = "full" | "described" | "names" | "cards";

export interface Layout {
  shape: Shape;
  /** The slots stand closer together. */
  close: boolean;
}

// The widths of the columns in Grid.svelte: a slot, a slot that stands
// closer, the button at the end, and the least a name can do with.
const slot = 88;
const closer = 80;
const action = 128;
const name = 190;

/** The space between the grid and the details beside it. */
export const gap = 20;

/** How the grid fits in `room` pixels, with a slot for each runtime. */
export function layoutOf(room: number, runtimes: number): Layout {
  const rest = room - action - runtimes * slot;
  if (rest >= 640) return { shape: "full", close: false };
  if (rest >= 400) return { shape: "described", close: false };
  if (rest >= name) return { shape: "names", close: false };
  const close = room - action - runtimes * closer >= name;
  return { shape: close ? "names" : "cards", close };
}

/**
 * The width of the details beside the grid, on a page of `width` pixels.
 * It is 0 where they cover the page instead: on a small one, and where
 * the grid would not stay a table, which moves the row that was clicked.
 */
export function sideOf(width: number, runtimes: number): number {
  const side = Math.round(Math.min(460, Math.max(360, width * 0.3)));
  return width < 1040 || layoutOf(width - side - gap, runtimes).shape === "cards" ? 0 : side;
}
