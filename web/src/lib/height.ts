/** Keeps a style variable of the page at the height of a bar: what sticks or floats beside it needs that, and its text decides it. */
export function heightAs(node: HTMLElement, variable: `--${string}`) {
  const sizes = new ResizeObserver(() => document.documentElement.style.setProperty(variable, `${node.offsetHeight}px`));
  sizes.observe(node);
  return { destroy: () => sizes.disconnect() };
}
