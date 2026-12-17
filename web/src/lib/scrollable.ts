// Makes a box a tab stop only while its content overflows it: the
// keyboard can then reach the box and scroll it with the arrow keys
// (a diff file, a file preview, a drawer body, verb output), and a box
// with nothing to scroll costs no Tab press.

// a few pixels hidden are not worth a Tab press
const SLACK = 8;

export function scrollable(node: HTMLElement, label?: string) {
  const update = () => {
    const over = node.scrollWidth > node.clientWidth + SLACK || node.scrollHeight > node.clientHeight + SLACK;
    if (over) {
      node.tabIndex = 0;
      if (label) node.setAttribute("aria-label", label);
      node.setAttribute("role", "region");
    } else {
      node.removeAttribute("tabindex");
      node.removeAttribute("role");
      node.removeAttribute("aria-label");
    }
  };
  const sizes = new ResizeObserver(update);
  const watch = () => {
    sizes.disconnect();
    sizes.observe(node);
    // content that grows inside a box of fixed size does not resize the box
    for (const child of node.children) sizes.observe(child);
  };
  // content swapped while the box is open: watch the new children too
  const content = new MutationObserver(() => {
    watch();
    update();
  });
  content.observe(node, { childList: true, subtree: true, characterData: true });
  watch();
  update();
  return {
    update(next?: string) {
      label = next;
      update();
    },
    destroy() {
      sizes.disconnect();
      content.disconnect();
    },
  };
}
