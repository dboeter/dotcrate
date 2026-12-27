import { existsSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test, type DotCrate, type Setup } from "./dotcrate";
import { approveOnly, check, dock, go, holdJob, install, markReviewed, notice, row, source, waits } from "./steps";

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
  await approveOnly(page, "src-a/gamma");
  await install(page);
}

const srcA = (page: Page) => source(page, "src-a");
const postponed = (page: Page) => srcA(page).getByTestId("postponed");
const available = (page: Page) => srcA(page).getByRole("link", { name: "Review update" });
const apply = (page: Page) => dock(page).getByRole("button", { name: "Update source" });

async function postpone(page: Page, reason: string): Promise<void> {
  await available(page).click();
  await page.getByLabel(/^Reason/).fill(reason);
  await page.getByRole("button", { name: "Postpone" }).click();
  await expect(notice(page)).toContainText("Update postponed. Your config is unchanged.");
  await expect(page.getByRole("heading", { level: 1, name: "Sources" })).toBeVisible();
}

async function historyOf(page: Page, name: string) {
  await go(page, "Sources");
  await page.getByRole("button", { name: `History of ${name}` }).click();
  return page.getByRole("dialog", { name: /^Source history/ });
}

test("a postponed update changes nothing, survives a restart and is checked again before review", async ({ page, dotcrate }) => {
  await installCurrent(page);
  const before = files(dotcrate);
  refNames(dotcrate, "b");
  await check(page);

  // mixed results: each source says its own, and the failure does not hide the update
  await expect(srcA(page)).toContainText("Update available");
  await expect(srcA(page)).toContainText("Affects claude.");
  await expect(srcA(page).getByTestId("failed")).toHaveCount(0);
  await expect(source(page, "src-b").getByTestId("failed")).toContainText("the remote is down");
  await expect(source(page, "src-c")).toContainText("Up to date");
  await expect(notice(page)).toContainText("1 source check failed. 1 source update available.");
  await expect(waits(page, "Sources")).toHaveText("1 update");

  await postpone(page, "after the release");
  await expect(available(page)).toHaveCount(0);
  await expect(waits(page, "Sources")).toHaveCount(0);
  await expect(postponed(page)).toContainText("Your reason: after the release");
  expect(files(dotcrate)).toEqual(before);

  await dotcrate.restart(page);
  await go(page, "Sources");
  await expect(postponed(page)).toContainText(sha("b").slice(0, 10));

  // a bulk check does not bring the same revision up again
  await check(page);
  await expect(notice(page)).toContainText("1 update still postponed.");
  await expect(available(page)).toHaveCount(0);
  await go(page, "Components");
  await expect(row(page, "skills/src-a/gamma")).toBeVisible();
  await expect(page.getByRole("link", { name: "Review update" })).toHaveCount(0);
  // nor does the address it had
  await page.evaluate((at) => (location.hash = at), `#update/${Buffer.from("src-a").toString("base64url")}`);
  await expect(page.getByText("No update is waiting for this source.")).toBeVisible();

  // resuming approves nothing: the review starts from the beginning
  await go(page, "Sources");
  await postponed(page).getByRole("button", { name: "Resume review" }).click();
  await expect(page.getByTestId("changed")).toContainText("needs review");
  await expect(apply(page)).toBeDisabled();
  expect(files(dotcrate)).toEqual(before);
  await markReviewed(page, "gamma");
  await page.getByLabel(/^Reason/).fill("the release is out");
  await apply(page).click();
  await expect(notice(page)).toContainText("Source updated.");
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("b"));

  // the history holds both decisions, and the postponement is over
  const entries = (await historyOf(page, "src-a")).getByTestId("history-entry");
  await expect(entries).toHaveCount(2);
  await expect(entries.first()).toContainText("Your reason: the release is out");
  await expect(entries.first()).toContainText("approval recorded");
  await expect(entries.last()).toContainText("Your reason: after the release");
  await page.keyboard.press("Escape");
  await expect(postponed(page)).toHaveCount(0);
});

test("a ref that moved past the postponed revision shows the other one", async ({ page, dotcrate }) => {
  await installCurrent(page);
  refNames(dotcrate, "b");
  await check(page);
  await postpone(page, "");
  refNames(dotcrate, "d");
  await postponed(page).getByRole("button", { name: "Resume review" }).click();
  const main = page.locator("main");
  await expect(main).toContainText(`From ${sha("a")} to ${sha("d")}`);
  await expect(main).not.toContainText(sha("b"));
  await page.getByRole("link", { name: "Back to sources" }).click();
  await expect(srcA(page)).toContainText("The ref now names another revision than the one you postponed");
  await expect(postponed(page)).toContainText(sha("b").slice(0, 10));

  // the postponed revision itself can still be reviewed
  await postponed(page).getByRole("button", { name: "Review this revision" }).click();
  await expect(main).toContainText(`From ${sha("a")} to ${sha("b")}`);
  await expect(page.getByTestId("changed")).toContainText("needs review");
});

test("a review that is ready on another screen is offered there, and moves nobody", async ({ page, dotcrate }) => {
  refNames(dotcrate, "b");
  await check(page);
  await postpone(page, "");
  const letGo = await holdJob(page);
  await postponed(page).getByRole("button", { name: "Resume review" }).click();
  await go(page, "Install");
  letGo();
  await expect(notice(page)).toHaveText("The review of src-a is ready.");
  await expect(page.getByRole("heading", { level: 1, name: "Install" })).toBeVisible();
  await page.getByRole("button", { name: "Open the review" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Update src-a" })).toBeVisible();
});

test("a CLI update and its reason show in the history, and a damaged line does not hide them", async ({ page, dotcrate }) => {
  refNames(dotcrate, "b");
  dotcrate.cli("update", "src-a", "--note", "from the terminal");
  const dir = join(dotcrate.home, ".dotcrate/source-history");
  const file = join(dir, readdirSync(dir)[0]!);
  writeFileSync(file, readFileSync(file, "utf8") + "{damaged\n");
  const history = await historyOf(page, "src-a");
  await expect(history).toContainText("from the terminal");
  await expect(history).toContainText("1 line of the history file cannot be read");
  expect(existsSync(join(dotcrate.home, ".claude/skills/gamma"))).toBe(false);
});

test("a failed check of a postponed source says so beside the postponement", async ({ page, dotcrate }) => {
  refNames(dotcrate, "b");
  await check(page);
  await postpone(page, "later");
  // the check finds the postponed revision and stages it; the next one fails
  await check(page);
  await expect(notice(page)).toContainText("1 update still postponed.");
  writeFileSync(join(dotcrate.home, "rev"), "down");
  await check(page);
  await expect(srcA(page).getByTestId("failed")).toContainText("src-a is down");
  await expect(postponed(page)).toContainText("Your reason: later");
  await expect(available(page)).toHaveCount(0);
});

test("a reason the history could not keep is handed back", async ({ page, dotcrate }) => {
  await installCurrent(page);
  refNames(dotcrate, "b");
  await check(page);
  await available(page).click();
  await markReviewed(page, "gamma");
  await page.getByLabel(/^Reason/).fill("the fix we waited for");
  const dir = join(dotcrate.home, ".dotcrate/source-history");
  rmSync(dir, { recursive: true, force: true });
  writeFileSync(dir, "in the way");
  await apply(page).click();
  await expect(notice(page)).toContainText("Source updated.");
  await expect(notice(page)).toContainText("could not record this or your reason: “the fix we waited for”");
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("b"));
});

test("a new ref at the same pin shows in the history with its reason", async ({ page, dotcrate }) => {
  refNames(dotcrate, "a");
  dotcrate.cli("update", "src-a", "--ref", "rel1", "--note", "follow the release");
  await page.getByRole("button", { name: "Refresh" }).click();
  const history = await historyOf(page, "src-a");
  await expect(history).toContainText("The ref went from main to rel1.");
  await expect(history).toContainText("Your reason: follow the release");
});

const nothingBorrowed = { ...Object.fromEntries(Object.entries(setup.files!).filter(([path]) => path !== gamma)), "upstream/src-a/README.md": "a\n" };

test.describe("a config that has its own components only", () => {
  test.use({ setup: { ...setup, files: { ...nothingBorrowed, "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: my own\n---\n" } } });

  test("a filter on an origin that only an update has ends with the update", async ({ page, dotcrate }) => {
    refNames(dotcrate, "b");
    await check(page);
    await go(page, "Components");
    await page.getByLabel("Origin", { exact: true }).selectOption("src-a");
    await expect(page.locator("[data-offer]")).toContainText("gamma");
    await expect(row(page, "skills/own/alpha")).toHaveCount(0);
    await go(page, "Sources");
    await srcA(page).getByRole("button", { name: "Discard" }).click();
    await go(page, "Components");
    await expect(row(page, "skills/own/alpha")).toBeVisible();
    await expect(page.getByRole("button", { name: "Clear filters" })).toHaveCount(0);
  });
});

test.describe("a config without components", () => {
  test.use({ setup: { ...setup, files: nothingBorrowed } });

  test("lists what an update would add, and says how to start once it is postponed", async ({ page, dotcrate }) => {
    refNames(dotcrate, "b");
    await check(page);
    await go(page, "Components");
    await expect(page.locator("[data-offer]")).toContainText("gamma");
    await go(page, "Sources");
    await postpone(page, "");
    // the next check finds the same revision, which stays put off
    await check(page);
    await go(page, "Components");
    await expect(page.getByRole("heading", { name: "Use your own" })).toBeVisible();
  });
});
