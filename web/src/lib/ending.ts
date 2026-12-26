// Says when a person has reached the end of what they came to read: the
// approve button follows the files, so it waits for this. The short wait
// keeps a double click on one approval from giving the next one unread.
const settle = 500;

export function ending(node: HTMLElement, onend: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const seen = new IntersectionObserver(
    ([entry]) => {
      clearTimeout(timer);
      if (entry?.isIntersecting) timer = setTimeout(onend, settle);
    },
    // the dock covers the foot of the window
    { rootMargin: "0px 0px -56px 0px" },
  );
  seen.observe(node);
  return {
    destroy() {
      clearTimeout(timer);
      seen.disconnect();
    },
  };
}

/** Moves on by most of a screen, for a reader with a mouse. */
export function readOn(): void {
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  window.scrollBy({ top: Math.round(window.innerHeight * 0.7), behavior: still ? "auto" : "smooth" });
}
