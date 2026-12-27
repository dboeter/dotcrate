import { execFileSync, spawn, type ChildProcessWithoutNullStreams } from "node:child_process";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { test as base, expect, type Page } from "@playwright/test";

/**
 * One dotcrate-ui over a hermetic config, started with --no-open under a
 * pseudo-terminal (script), so approval is on and Ctrl-C can be sent
 * through the terminal. Its input stays open until the flow ends.
 */
export class DotCrate {
  output = "";
  exited!: Promise<number | null>;
  private proc!: ChildProcessWithoutNullStreams;

  constructor(
    readonly home: string,
    readonly config: string,
    private readonly path: string,
    /** The file: URL of the fixture's local git repository, if any. */
    readonly remote: string,
  ) {
    this.spawn();
  }

  private spawn(): void {
    const { home, config, path, remote } = this;
    this.output = "";
    const bin = process.env.DOTCRATE_UI_BIN;
    if (!bin) throw new Error("DOTCRATE_UI_BIN is not set: the global setup did not run");
    this.proc = spawn("script", ["-qfec", `'${bin}' --no-open`, "/dev/null"], {
      env: { PATH: path, HOME: home, DOTCRATE_CONFIG: config, TERM: "dumb", REMOTE_DIR: remote.replace(/^file:\/\//, "") },
    });
    this.proc.stdout.on("data", (d: Buffer) => (this.output += d.toString()));
    this.proc.stderr.on("data", (d: Buffer) => (this.output += d.toString()));
    this.exited = new Promise((resolve) => this.proc.on("exit", (code) => resolve(code)));
  }

  /** Stops dotcrate-ui and opens the page of a new one on the same config and home. */
  async restart(page: Page): Promise<void> {
    this.ctrlC();
    await this.exited;
    this.spawn();
    await page.goto(await this.launchURL());
    await expect(page.getByRole("heading", { level: 1, name: "Components" })).toBeVisible();
  }

  /** Waits until the terminal shows text matching re, after `from`. */
  async waitFor(re: RegExp, from = 0): Promise<RegExpMatchArray> {
    await expect.poll(() => re.test(this.output.slice(from)), { message: `terminal shows ${re}:\n${this.output}` }).toBe(true);
    return this.output.slice(from).match(re)!;
  }

  async launchURL(): Promise<string> {
    // the token is base64url, and the line must be whole
    const m = await this.waitFor(/open (http:\/\/127\.0\.0\.1:\d+\/launch\?t=[\w-]+)\r?\n/);
    return m[1]!;
  }

  /** Types Ctrl-C into the terminal, which sends SIGINT to dotcrate-ui. */
  ctrlC(): void {
    this.proc.stdin.write("\x03");
  }

  get running(): boolean {
    return this.proc.exitCode === null && this.proc.signalCode === null;
  }

  stop(): void {
    if (this.running) this.proc.kill("SIGKILL");
  }

  /** Runs a dotcrate verb on the same config, as a person in another terminal would. */
  cli(...args: string[]): void {
    const bin = process.env.DOTCRATE_BIN;
    if (!bin) throw new Error("DOTCRATE_BIN is not set: the global setup did not run");
    execFileSync(bin, args, {
      env: { PATH: this.path, HOME: this.home, DOTCRATE_CONFIG: this.config, TERM: "dumb" },
      stdio: "pipe",
    });
  }

  read(rel: string): string {
    return readFileSync(join(this.config, rel), "utf8");
  }

  write(rel: string, content: string | Uint8Array): void {
    write(join(this.config, rel), content);
  }
}

function write(path: string, content: string | Uint8Array): void {
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, content);
}

/**
 * What a flow's config holds. `files` (paths relative to the config
 * directory) replace the default config of two own skills. `vendir` is
 * the body of a fake vendir script, first on PATH: install (when it fetches), update and add
 * run it in the config directory. `remote` files become a local git
 * repository, whose path the script finds in $REMOTE_DIR.
 */
export interface Setup {
  files?: Record<string, string | Uint8Array>;
  vendir?: string;
  remote?: Record<string, string>;
}

const ownSkills: Record<string, string> = {
  "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n# alpha\n",
  "skills/beta/SKILL.md": "---\nname: beta\ndescription: beta skill for tests\n---\n\n# beta\n",
  "install.yml": "# header kept\nruntimes:\n  claude:\n    skills: all # every skill\n",
};

function fixture(setup: Setup): { home: string; config: string; path: string; remote: string; cleanup: () => void } {
  const root = mkdtempSync(join(tmpdir(), "dotcrate-ui-flow-"));
  const home = join(root, "home");
  const config = join(root, "config");
  mkdirSync(join(home, ".claude"), { recursive: true });
  for (const [rel, content] of Object.entries(setup.files ?? ownSkills)) write(join(config, rel), content);
  let path = process.env.PATH ?? "";
  if (setup.vendir !== undefined) {
    const bin = join(root, "bin");
    write(join(bin, "vendir"), "#!/bin/sh\n" + setup.vendir + "\n");
    chmodSync(join(bin, "vendir"), 0o755);
    path = bin + ":" + path;
  }
  let remote = "";
  if (setup.remote) {
    const dir = join(root, "remote");
    for (const [rel, content] of Object.entries(setup.remote)) write(join(dir, rel), content);
    const git = (...args: string[]) => execFileSync("git", args, { cwd: dir, stdio: "pipe" });
    git("init", "-q", "-b", "main");
    git("add", "-A");
    git("-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-qm", "init");
    remote = "file://" + dir;
  }
  return { home, config, path, remote, cleanup: () => rmSync(root, { recursive: true, force: true }) };
}

/**
 * Opens the launch URL in the page and fails the flow on any content
 * security policy violation (gui.md, Local security).
 */
async function launch(page: Page, dotcrate: DotCrate, violations: string[]): Promise<void> {
  // The page hands each violation to the test process at once, so a
  // reload or a page that no longer answers cannot lose one; the binding
  // and the init script come back on every load.
  await page.exposeFunction("dotcrateCspViolation", (v: string) => violations.push(v));
  await page.addInitScript(() => {
    const w = window as unknown as { dotcrateCspViolation: (v: string) => Promise<void>; dotcrateCspPending: Promise<void>[] };
    w.dotcrateCspPending = [];
    document.addEventListener("securitypolicyviolation", (e) => {
      w.dotcrateCspPending.push(w.dotcrateCspViolation(`${e.violatedDirective} ${e.blockedURI}`));
    });
  });
  page.on("console", (m) => {
    if (/Content Security Policy/i.test(m.text())) violations.push(m.text());
  });
  const url = await dotcrate.launchURL();
  await page.goto(url);
  await expect(page.getByRole("heading", { level: 1, name: "Components" })).toBeVisible();
  // the key left the address bar
  expect(new URL(page.url()).hash).toBe("");
}

/**
 * Waits until every violation the page has seen has reached the test
 * process. The browser dispatches the event as a task and the binding
 * call is a message, so a violation in a flow's last moment can still
 * be on its way when the flow ends.
 */
async function flushViolations(page: Page): Promise<void> {
  if (page.isClosed()) return;
  await page.evaluate(async () => {
    await new Promise((r) => setTimeout(r, 0));
    await Promise.all((window as unknown as { dotcrateCspPending: Promise<void>[] }).dotcrateCspPending);
  });
}

export const test = base.extend<{ setup: Setup; dotcrate: DotCrate }>({
  setup: [{}, { option: true }],
  // auto: every flow gets its dotcrate-ui and a launched page, also one that
  // does not name the fixture
  dotcrate: [
    async ({ page, setup }, use) => {
    const f = fixture(setup);
    const dotcrate = new DotCrate(f.home, f.config, f.path, f.remote);
    const violations: string[] = [];
    try {
      await launch(page, dotcrate, violations);
      await use(dotcrate);
      await flushViolations(page);
      expect(violations, "content security policy violations").toEqual([]);
    } finally {
      dotcrate.stop();
      f.cleanup();
    }
    },
    { auto: true },
  ],
});

export { expect };
