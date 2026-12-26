/**
 * Brings a node into sight in the box that scrolls it, and moves nothing
 * else: scrollIntoView would move the page around the box too.
 */
export function showInBox(node: Element): void {
  let box = node.parentElement;
  while (box && !/auto|scroll/.test(getComputedStyle(box).overflowY)) box = box.parentElement;
  if (!box) return;
  const at = node.getBoundingClientRect();
  const frame = box.getBoundingClientRect();
  if (at.top >= frame.top && at.bottom <= frame.bottom) return;
  box.scrollTop += at.top - frame.top - (box.clientHeight - at.height) / 2;
}

/** Keeps the item a list is on in sight, however long the list is. */
export function onItem(node: HTMLElement, on: boolean) {
  const show = (now: boolean) => {
    if (now) showInBox(node);
  };
  show(on);
  return { update: show };
}
