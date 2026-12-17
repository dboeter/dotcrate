// Calls onescape when Escape is pressed anywhere inside the node: an
// inline form or question that closes like a panel, without trapping focus.
export function escape(node: HTMLElement, onescape: () => void) {
  let handler = onescape;
  const listen = (e: KeyboardEvent) => {
    if (e.key === "Escape") handler();
  };
  node.addEventListener("keydown", listen);
  return {
    update(next: () => void) {
      handler = next;
    },
    destroy() {
      node.removeEventListener("keydown", listen);
    },
  };
}
