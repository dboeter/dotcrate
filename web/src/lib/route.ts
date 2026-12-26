// The page has no router: the address after # names the screen, and what
// it is about, so Back works and a reload stays where it was.

const screens = ["components", "review", "install", "sources", "update", "add", "runtimes"] as const;
export type Screen = (typeof screens)[number];

export interface Route {
  screen: Screen;
  args: string[];
}

/** Addresses of earlier versions, which a bookmark or a history can hold. */
const aliases = new Map<string, Route>([
  ["files", { screen: "install", args: ["files"] }],
  ["status", { screen: "install", args: [] }],
  ["plan", { screen: "install", args: [] }],
]);

export function href(screen: Screen, ...args: string[]): string {
  return "#" + [screen, ...args.map(encodeURIComponent)].join("/");
}

/** Whether a screen is still open. A slow answer can come when the reader is elsewhere, and then it moves nobody. */
export const isOpen = (screen: Screen): boolean => parseRoute(location.hash).screen === screen;

export function parseRoute(hash: string): Route {
  const [name = "", ...rest] = hash.replace(/^#/, "").split("/");
  const alias = aliases.get(name);
  if (alias) return alias;
  const screen = screens.find((s) => s === name);
  if (!screen) return { screen: "components", args: [] };
  try {
    return { screen, args: rest.map(decodeURIComponent) };
  } catch {
    return { screen, args: [] }; // a damaged escape
  }
}
