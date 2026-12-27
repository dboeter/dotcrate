// Keeps keyboard focus inside a panel that covers the page: the side
// panel, the phone menu, the component details on a narrow screen.
// While active, focus moves to the first control in the node (or the one
// marked data-autofocus), Tab and Shift-Tab cycle inside it (and through
// the floating notice, which shows above every panel), Escape
// calls onclose, and on release focus returns to what had it before.

export interface TrapOptions {
  active: boolean;
  onclose: () => void;
}

// Open traps, innermost last: only the innermost one handles keys, so a
// panel opened over another closes alone.
const stack: { node: HTMLElement }[] = [];

// A key press one panel handled: the browser runs pending updates between
// listeners, so once that panel closes the next one would take the same press.
const handled = new WeakSet<Event>();

/** Puts focus back where the keyboard was working after its control went
 *  away: `near` it, else the innermost open panel, else the screen. */
export function regainFocus(near?: HTMLElement | null): void {
  // after the next frame, so a button the action disabled shows as such
  requestAnimationFrame(() => {
    const usable = (el: Element | null): el is HTMLElement => el instanceof HTMLElement && el.isConnected && !el.hasAttribute("disabled") && el.getClientRects().length > 0;
    const a = document.activeElement;
    if (a !== document.body && usable(a)) return;
    if (near && usable(near)) {
      near.focus({ preventScroll: true });
      return;
    }
    const top = stack[stack.length - 1];
    const auto = top?.node.querySelector<HTMLElement>("[data-autofocus]") ?? null;
    const target = top ? (usable(auto) ? auto : [...top.node.querySelectorAll<HTMLElement>(focusable)].find(usable)) : document.querySelector<HTMLElement>(".content");
    // the screen takes focus where it is: scrolling to its top would slide
    // the title under the sticky top bar
    target?.focus({ preventScroll: !top });
  });
}

/** Keeps the keyboard at the dock when the button it used there went away. */
export const regainDock = (): void => regainFocus(document.querySelector<HTMLElement>(".dock"));

const focusable = "button, a[href], input, select, textarea, summary, [tabindex]:not([tabindex='-1'])";

export function trap(node: HTMLElement, options: TrapOptions) {
  let opts = options;
  let opener: HTMLElement | null = null;
  let on = false;
  const id = { node };

  // the floating notice (data-trap-extra) shows above every panel, so its
  // controls join the cycle after the panel's own
  function controls(): HTMLElement[] {
    const extra = [...document.querySelectorAll<HTMLElement>("[data-trap-extra]")].flatMap((x) => [...x.querySelectorAll<HTMLElement>(focusable)]);
    return [...node.querySelectorAll<HTMLElement>(focusable), ...extra].filter((el) => !el.hasAttribute("disabled") && el.getClientRects().length > 0);
  }

  function onKey(e: KeyboardEvent) {
    if (handled.has(e) || stack[stack.length - 1] !== id) return;
    handled.add(e);
    if (e.key === "Escape") {
      opts.onclose();
      return;
    }
    if (e.key !== "Tab") return;
    // the trap moves focus itself, in the order of its list: the notice
    // sits elsewhere in the page, so the browser's own order would leave
    const all = controls();
    if (all.length === 0) return;
    e.preventDefault();
    const at = all.indexOf(document.activeElement as HTMLElement);
    const step = e.shiftKey ? -1 : 1;
    const next = at === -1 ? (e.shiftKey ? all.length - 1 : 0) : (at + step + all.length) % all.length;
    all[next]?.focus();
  }

  function start(inPlace = false) {
    on = true;
    // turned on in place under an open panel: it waits below that panel
    const under = inPlace && stack.length > 0;
    if (under) stack.unshift(id);
    else stack.push(id);
    const html = document.documentElement;
    if (!html.classList.contains("held")) {
      html.style.paddingRight = `${window.innerWidth - html.clientWidth}px`;
      html.classList.add("held");
    }
    opener = !under && document.activeElement instanceof HTMLElement ? document.activeElement : null;
    window.addEventListener("keydown", onKey);
    if (under) return;
    // after the node is laid out, so offsetParent is set
    queueMicrotask(() => {
      if (!on) return;
      const target = node.querySelector<HTMLElement>("[data-autofocus]") ?? controls()[0];
      target?.focus();
    });
  }

  function stop(later = false) {
    on = false;
    stack.splice(stack.indexOf(id), 1);
    if (stack.length === 0) {
      document.documentElement.classList.remove("held");
      document.documentElement.style.paddingRight = "";
    }
    window.removeEventListener("keydown", onKey);
    const back = opener;
    opener = null;
    const hand = () => {
      // a panel still shown when its trap ends (the details docking beside
      // the list on a widened window) keeps the focus the keyboard has in it
      const a = document.activeElement;
      const shown = a instanceof HTMLElement && !a.hasAttribute("disabled") && a.getClientRects().length > 0;
      if (later && shown && node.contains(a)) return;
      // a panel opened over this one (a preview over the details) keeps its focus
      const inner = stack[stack.length - 1];
      if (later && shown && inner && inner.node.contains(a)) return;
      // an opener hidden since (the menu button on a widened window) cannot
      // take focus; it goes to the next panel out, or the screen
      if (back && back !== document.body && back.isConnected && back.getClientRects().length > 0) back.focus();
      else regainFocus();
    };
    // deactivated in place, the panel may be hiding: judge after the frame
    if (later) requestAnimationFrame(hand);
    else hand();
  }

  if (opts.active) start();
  return {
    update(next: TrapOptions) {
      opts = next;
      if (next.active && !on) start(true);
      else if (!next.active && on) stop(true);
    },
    destroy() {
      if (on) stop();
    },
  };
}
