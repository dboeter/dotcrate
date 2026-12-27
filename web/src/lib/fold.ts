/**
 * Opens or closes a fold when the reason for it changes. An `open`
 * attribute would undo the reader's own choice on every new state.
 */
export function openWhen(node: HTMLDetailsElement, want: boolean) {
  let last = want;
  node.open = want;
  return {
    update(next: boolean) {
      if (next !== last) node.open = last = next;
    },
  };
}
