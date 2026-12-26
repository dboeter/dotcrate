// Says when a person has reached the end of what they came to read: the
// approve button follows the files, so it waits for this. The short wait
// keeps a double click on one approval from giving the next one unread.
const settle = 500;

export function ending(node: HTMLElement, onend: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let seen: IntersectionObserver | undefined;
  // the dock covers the foot of the window, and its text decides how much
  const dock = document.querySelector<HTMLElement>(".dock");
  const watch = () => {
    clearTimeout(timer);
    seen?.disconnect();
    seen = new IntersectionObserver(
      ([entry]) => {
        clearTimeout(timer);
        if (entry?.isIntersecting) timer = setTimeout(onend, settle);
      },
      { rootMargin: `0px 0px -${dock?.offsetHeight ?? 0}px 0px` },
    );
    seen.observe(node);
  };
  // it reports once at the start too
  const sizes = new ResizeObserver(watch);
  sizes.observe(dock ?? node);
  return {
    destroy() {
      clearTimeout(timer);
      sizes.disconnect();
      seen?.disconnect();
    },
  };
}

/** Moves on by most of a screen, for a reader with a mouse. A file that was never open opens when it is its turn. */
export function readOn(): void {
  const behavior = matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth";
  const step = Math.round(window.innerHeight * 0.7);
  const closed = document.querySelector<HTMLElement>("[data-unread]");
  if (closed && closed.getBoundingClientRect().top < step) {
    closed.click();
    closed.scrollIntoView({ block: "start", behavior });
    return;
  }
  window.scrollBy({ top: step, behavior });
}
