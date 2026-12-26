// Makes a grid of controls one Tab stop. A row carries data-row and each
// control in it data-cell with a column name in data-col; the arrow keys,
// Home and End move between them. Controls render with tabindex -1, and
// this action gives 0 to the one the keyboard was on last.

const visible = (el: HTMLElement) => el.getClientRects().length > 0 && !el.hasAttribute("disabled");

export function rover(root: HTMLElement) {
  let current: HTMLElement | null = null;

  const cellsIn = (row: Element) => [...row.querySelectorAll<HTMLElement>("[data-cell]")].filter(visible);

  function hold(el: HTMLElement) {
    if (current && current !== el) current.tabIndex = -1;
    el.tabIndex = 0;
    current = el;
  }

  /** The rows come and go with every filter, so the stop can vanish. */
  function settle() {
    if (current && root.contains(current) && visible(current)) return;
    const first = [...root.querySelectorAll<HTMLElement>("[data-cell]")].find(visible);
    if (first) hold(first);
  }

  function vertical(from: HTMLElement, step: 1 | -1): HTMLElement | undefined {
    const rows = [...root.querySelectorAll("[data-row]")];
    const row = from.closest("[data-row]");
    // a slot the runtime cannot take has no control: look further in the same column
    for (let i = rows.findIndex((r) => r === row) + step; i >= 0 && i < rows.length; i += step) {
      const cell = cellsIn(rows[i]!).find((c) => c.dataset.col === from.dataset.col);
      if (cell) return cell;
    }
    return undefined;
  }

  function target(from: HTMLElement, key: string): HTMLElement | undefined {
    const row = from.closest("[data-row]");
    const cells = row ? cellsIn(row) : [];
    switch (key) {
      case "ArrowRight": return cells[cells.indexOf(from) + 1];
      case "ArrowLeft": return cells[cells.indexOf(from) - 1];
      case "Home": return cells[0];
      case "End": return cells.at(-1);
      case "ArrowDown": return vertical(from, 1);
      case "ArrowUp": return vertical(from, -1);
      default: return undefined;
    }
  }

  function onKey(e: KeyboardEvent) {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey || !["ArrowRight", "ArrowLeft", "ArrowDown", "ArrowUp", "Home", "End"].includes(e.key)) return;
    const from = (e.target as HTMLElement).closest<HTMLElement>("[data-cell]");
    if (!from) return; // an open menu has keys of its own
    e.preventDefault();
    target(from, e.key)?.focus();
  }

  function onFocus(e: FocusEvent) {
    const cell = (e.target as HTMLElement).closest<HTMLElement>("[data-cell]");
    if (cell) hold(cell);
  }

  root.addEventListener("keydown", onKey);
  root.addEventListener("focusin", onFocus);
  const rows = new MutationObserver(settle);
  rows.observe(root, { childList: true, subtree: true });
  settle();
  return {
    destroy() {
      rows.disconnect();
      root.removeEventListener("keydown", onKey);
      root.removeEventListener("focusin", onFocus);
    },
  };
}
