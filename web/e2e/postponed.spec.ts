import { existsSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test, type DotCrate, type Setup } from "./dotcrate";

// Postponing an update and taking it up again: across a restart,
// with a ref that moves meanwhile, beside sources whose checks fail.

const sha = (c: string) => c.repeat(40);
const gamma = "upstream/src-a/skills/gamma/SKILL.md";
const skill = (body: string) => `---\nname: gamma\ndescription: gamma for tests\n---\nversion ${body}\n`;
const contents = (line: (name: string) => string) => ["src-a", "src-b", "src-c"].map((n) => `      - path: ${n}\n        git: ${line(n)}\n`).join("");

// src-a's ref names the commit in $HOME/rev, src-b's remote is down, and
// src-c never moves. A --locked sync takes the commit from the lock.
const vendir = [
  "set -eu",
  'case "$*" in',
  "  *upstream/src-b*) echo 'the remote is down' >&2; exit 1 ;;",
  "  *upstream/src-c*) mkdir -p upstream/src-c; echo c >upstream/src-c/README.md; exit 0 ;;",
  "  *--locked*) ;;",
  `  *) if [ "$(cat "$HOME/rev")" = down ]; then echo 'src-a is down' >&2; exit 1; fi ;;`,
  "esac",
  'case "$*" in',
  "  *--locked*) ;;",
  `  *) sed -i "/path: src-a/{n;s/sha: [0-9a-f]*/sha: $(cat "$HOME/rev")/}" dotcrate.lock ;;`,
  "esac",
  "at=$(sed -n '/path: src-a/{n;s/.*sha: \\([0-9a-f]*\\).*/\\1/p}' dotcrate.lock)",
  "mkdir -p upstream/src-a/skills/gamma",
  `printf '%s\\n' '---' 'name: gamma' 'description: gamma for tests' '---' "version $at" >${gamma}`,
].join("\n");

const setup: Setup = {
  files: {
    [gamma]: skill(sha("a")),
    "upstream/src-b/README.md": "b\n",
    "upstream/src-c/README.md": "c\n",
    "sources.yml":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n" +
      contents((n) => `{url: https://example.com/${n}, ref: main}`),
    "dotcrate.lock":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n" +
      contents((n) => `{sha: ${sha(n === "src-a" ? "a" : "c")}}`),
    "install.yml": "runtimes:\n  claude:\n    skills: all\n",
  },
  vendir,
};

test.use({ setup });

const refNames = (dotcrate: DotCrate, c: string) => writeFileSync(join(dotcrate.home, "rev"), sha(c));

/** Every file of the config and the runtime, by path. */
function files(dotcrate: DotCrate): Record<string, string> {
  const out: Record<string, string> = {};
  for (const root of [dotcrate.config, join(dotcrate.home, ".claude")]) {
    for (const rel of readdirSync(root, { recursive: true, encoding: "utf8" })) {
      const path = join(root, rel);
      if (statSync(path).isFile()) out[path] = readFileSync(path, "utf8");
    }
  }
  return out;
}

async function installCurrent(page: Page): Promise<void> {
  await page.getByRole("link", { name: "Review (1)" }).click();
  await page.locator("ul.library").getByRole("button", { name: "Review" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Approve src-a/gamma" }).click();
  await expect(page.getByRole("dialog")).toContainText("Component approved.");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Preview install" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Install", exact: true }).click();
  await expect(page.getByTestId("notice")).toContainText("Installed.");
}

const group = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const check = (page: Page) => page.getByRole("button", { name: "Check for updates" }).click();

async function postpone(page: Page, reason: string): Promise<void> {
  await group(page, "Updates available").getByRole("button", { name: "View changes" }).click();
  const panel = page.getByRole("dialog", { name: "Update source" });
  await panel.getByLabel(/^Reason/).fill(reason);
  await panel.getByRole("button", { name: "Postpone" }).click();
  await expect(panel).toHaveCount(0);
}

test("a postponed update changes nothing, survives a restart and is checked again before review", async ({ page, dotcrate }) => {
  await installCurrent(page);
  const before = files(dotcrate);
  refNames(dotcrate, "b");
  await page.getByRole("link", { name: "Sources" }).click();
  await check(page);

  // mixed results: each kind apart, and the failure does not hide the update
  await expect(group(page, "Updates available")).toContainText("src-a");
  await expect(group(page, "Updates available")).toContainText("Affects claude");
  await expect(group(page, "Failed checks")).toContainText("the remote is down");
  await expect(group(page, "Failed checks")).not.toContainText("src-a");
  await expect(group(page, "Up to date")).toContainText("src-c");
  await expect(page.getByTestId("notice")).toContainText("1 source check failed. 1 source update available.");

  await postpone(page, "after the release");
  await expect(group(page, "Updates available")).toHaveCount(0);
  await expect(group(page, "Postponed")).toContainText("after the release");
  expect(files(dotcrate)).toEqual(before);

  await dotcrate.restart(page);
  await page.getByRole("link", { name: "Sources" }).click();
  await expect(group(page, "Postponed")).toContainText(sha("b").slice(0, 10));

  // a bulk check does not bring the same revision up again
  await check(page);
  await expect(page.getByTestId("notice")).toContainText("1 update still postponed.");
  await expect(group(page, "Updates available")).toHaveCount(0);
  await page.getByRole("link", { name: "Components" }).click();
  await expect(page.getByRole("button", { name: "Review update" })).toHaveCount(0);

  // resuming approves nothing: the review starts from the beginning
  await page.getByRole("link", { name: "Sources" }).click();
  await group(page, "Postponed").getByRole("button", { name: "Resume review" }).click();
  const panel = page.getByRole("dialog", { name: "Update source" });
  await expect(panel).toContainText("needs review");
  await expect(panel.getByRole("button", { name: "Update source" })).toBeDisabled();
  expect(files(dotcrate)).toEqual(before);
  await panel.getByRole("button", { name: "Review next" }).click();
  await panel.getByRole("button", { name: "Mark reviewed" }).click();
  await panel.getByLabel(/^Reason/).fill("the release is out");
  await panel.getByRole("button", { name: "Update source" }).click();
  await expect(panel).toHaveCount(0);
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("b"));

  // the history holds both decisions, and the postponement is over
  await page.getByRole("link", { name: "Sources" }).click();
  await expect(group(page, "Postponed")).toHaveCount(0);
  await page.getByRole("button", { name: "History of src-a" }).click();
  const history = page.getByRole("dialog", { name: "Source history" });
  await expect(history.locator("ol > li")).toHaveCount(2);
  await expect(history.locator("ol > li").first()).toContainText("the release is out");
  await expect(history.locator("ol > li").first()).toContainText("approval recorded");
  await expect(history.locator("ol > li").last()).toContainText("after the release");
});

test("a ref that moved past the postponed revision shows the other one", async ({ page, dotcrate }) => {
  await installCurrent(page);
  refNames(dotcrate, "b");
  await page.getByRole("link", { name: "Sources" }).click();
  await check(page);
  await postpone(page, "");
  refNames(dotcrate, "d");
  await group(page, "Postponed").getByRole("button", { name: "Resume review" }).click();
  const panel = page.getByRole("dialog", { name: "Update source" });
  await expect(panel).toContainText(sha("d"));
  await expect(panel).not.toContainText(sha("b"));
  await page.keyboard.press("Escape");
  await expect(group(page, "Updates available")).toContainText("another revision than the one you postponed");
  await expect(group(page, "Postponed")).toContainText(sha("b").slice(0, 10));

  // the postponed revision itself can still be reviewed
  await group(page, "Postponed").getByRole("button", { name: "Review this revision" }).click();
  await expect(panel).toContainText(sha("b"));
  await expect(panel).toContainText("needs review");
});

test("a CLI update and its reason show in the history, and a damaged line does not hide them", async ({ page, dotcrate }) => {
  refNames(dotcrate, "b");
  dotcrate.cli("update", "src-a", "--note", "from the terminal");
  const dir = join(dotcrate.home, ".dotcrate/source-history");
  const file = join(dir, readdirSync(dir)[0]!);
  writeFileSync(file, readFileSync(file, "utf8") + "{damaged\n");
  await page.getByRole("link", { name: "Sources" }).click();
  await page.getByRole("button", { name: "History of src-a" }).click();
  const history = page.getByRole("dialog", { name: "Source history" });
  await expect(history).toContainText("from the terminal");
  await expect(history).toContainText("1 line of the history file cannot be read");
  expect(existsSync(join(dotcrate.home, ".claude/skills/gamma"))).toBe(false);
});

test("a failed check of a postponed source stands under Failed checks", async ({ page, dotcrate }) => {
  refNames(dotcrate, "b");
  await page.getByRole("link", { name: "Sources" }).click();
  await check(page);
  await postpone(page, "later");
  // the check finds the postponed revision and stages it; the next one fails
  await check(page);
  await expect(page.getByTestId("notice")).toContainText("1 update still postponed.");
  writeFileSync(join(dotcrate.home, "rev"), "down");
  await check(page);
  await expect(group(page, "Failed checks")).toContainText("src-a is down");
  await expect(group(page, "Postponed")).toContainText("later");
  await expect(group(page, "Updates available")).toHaveCount(0);
});

test("a reason the history could not keep is handed back", async ({ page, dotcrate }) => {
  await installCurrent(page);
  refNames(dotcrate, "b");
  await page.getByRole("link", { name: "Sources" }).click();
  await check(page);
  await group(page, "Updates available").getByRole("button", { name: "View changes" }).click();
  const panel = page.getByRole("dialog", { name: "Update source" });
  await panel.getByRole("button", { name: "Review next" }).click();
  await panel.getByRole("button", { name: "Mark reviewed" }).click();
  await panel.getByLabel(/^Reason/).fill("the fix we waited for");
  const dir = join(dotcrate.home, ".dotcrate/source-history");
  rmSync(dir, { recursive: true, force: true });
  writeFileSync(dir, "in the way");
  await panel.getByRole("button", { name: "Update source" }).click();
  await expect(panel).toHaveCount(0);
  await expect(page.getByTestId("notice")).toContainText("Source updated.");
  await expect(page.getByTestId("notice")).toContainText("could not record this or your reason: “the fix we waited for”");
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("b"));
});

test("a new ref at the same pin shows in the history with its reason", async ({ page, dotcrate }) => {
  refNames(dotcrate, "a");
  dotcrate.cli("update", "src-a", "--ref", "rel1", "--note", "follow the release");
  await page.getByRole("button", { name: "Refresh" }).click();
  await page.getByRole("link", { name: "Sources" }).click();
  await page.getByRole("button", { name: "History of src-a" }).click();
  const history = page.getByRole("dialog", { name: "Source history" });
  await expect(history).toContainText("ref main → rel1");
  await expect(history).toContainText("follow the release");
});
