/** Nobody reacts to something new this soon. A click that comes sooner, such as the second one of a double click, was meant for what stood there before. */
export const settle = 300;

/** The moment in which buttons that write do nothing, because they just came under the pointer. */
export class Rest {
  on = $state(false);
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor(private readonly ms = settle) {}

  /** Something came or moved. Attached to a button, it rests each time that one comes on screen. */
  start = (): void => {
    this.on = true;
    clearTimeout(this.timer);
    this.timer = setTimeout(() => (this.on = false), this.ms);
  };

  /** Does the work of one click. Clicks that come before it is done, or a moment later, do nothing. */
  async once(work: () => Promise<unknown>): Promise<void> {
    if (this.on) return;
    this.on = true;
    try {
      await work();
    } finally {
      this.start();
    }
  }
}
