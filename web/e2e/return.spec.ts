import { existsSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test, type DotCrate, type Setup } from "./dotcrate";
import { approveOnly, dock, go, install, markReviewed, notice, source, waits } from "./steps";

// Returning to an earlier revision through the normal checks.

const sha = (c: string) => c.repeat(40);
const gamma = "upstream/src-a/skills/gamma/SKILL.md";

// The ref names the commit in $HOME/rev; a --locked sync takes the one in
// the lock, and the remote no longer has dddd….
const vendir = [
  "set -eu",
  'case "$*" in',
  "  *--locked*) ;;",
  `  *) sed -i "s/sha: [0-9a-f]*/sha: $(cat "$HOME/rev")/" dotcrate.lock ;;`,
  "esac",
  "at=$(sed -n 's/.*sha: \\([0-9a-f]*\\).*/\\1/p' dotcrate.lock)",
  `if [ "$at" = ${sha("d")} ]; then echo "reference is not a tree: $at" >&2; exit 1; fi`,
  "mkdir -p upstream/src-a/skills/gamma",
  `printf '%s\\n' '---' 'name: gamma' 'description: gamma for tests' '---' "version $at" >${gamma}`,
].join("\n");

const setup: Setup = {
  files: {
    [gamma]: `---\nname: gamma\ndescription: gamma for tests\n---\nversion ${sha("a")}\n`,
    "sources.yml":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: https://example.com/a, ref: main}\n",
    "dotcrate.lock": `apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {sha: ${sha("a")}}\n`,
    "install.yml": "runtimes:\n  claude:\n    skills: all\n",
  },
  vendir,
};

test.use({ setup });

const installed = (dotcrate: DotCrate) => readFileSync(join(dotcrate.home, ".claude/skills/gamma/SKILL.md"), "utf8");

/** Moves src-a to the commit c… as a person in another terminal would. */
async function updateInTerminal(page: Page, dotcrate: DotCrate, c: string): Promise<void> {
  writeFileSync(join(dotcrate.home, "rev"), sha(c));
  dotcrate.cli("update", "src-a");
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(waits(page, "Components")).toHaveText("1 needs review");
}

async function openHistory(page: Page) {
  await go(page, "Sources");
  await page.getByRole("button", { name: "History of src-a" }).click();
  return page.getByRole("dialog", { name: /^Source history/ });
}

async function previewReturn(page: Page, c: string): Promise<void> {
  const history = await openHistory(page);
  await expect(history).toContainText("To put one installed file back, use its backups in Install.");
  await history.getByRole("button", { name: `Preview return to ${sha(c).slice(0, 10)}` }).click();
}

const apply = (page: Page) => dock(page).getByRole("button", { name: "Return to this revision" });

test("an approved revision comes back without a new review, and the runtime waits for install", async ({ page, dotcrate }) => {
  await approveOnly(page, "src-a/gamma");
  await install(page);
  await updateInTerminal(page, dotcrate, "b");
  await approveOnly(page, "src-a/gamma");
  await install(page);
  expect(installed(dotcrate)).toContain(sha("b"));

  await previewReturn(page, "a");
  await expect(page.getByRole("heading", { level: 1, name: "Return src-a to an earlier revision" })).toBeVisible();
  await expect(page.locator("main")).toContainText(`From ${sha("b")} to ${sha("a")}`);
  await expect(page.locator("main")).toContainText("Affects claude.");
  await expect(page.getByTestId("changed")).toContainText("approved before");
  await expect(page.getByRole("button", { name: "Postpone" })).toHaveCount(0);
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("b"));

  // discarding leaves everything where it was
  await page.getByRole("button", { name: "Discard" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Sources" })).toBeVisible();
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("b"));
  expect(dotcrate.read(gamma)).toContain(sha("b"));

  await previewReturn(page, "a");
  await page.getByLabel(/^Reason/).fill("b broke it");
  await apply(page).click();
  await expect(notice(page)).toContainText("The source is back at the earlier revision. Your runtimes are unchanged.");
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("a"));
  expect(dotcrate.read(gamma)).toContain(sha("a"));
  expect(installed(dotcrate)).toContain(sha("b"));
  await install(page);
  expect(installed(dotcrate)).toContain(sha("a"));

  const newest = (await openHistory(page)).getByTestId("history-entry").first();
  await expect(newest).toContainText("Return to an earlier revision");
  await expect(newest).toContainText("Your reason: b broke it");
});

test("a config edited after the preview expires it", async ({ page, dotcrate }) => {
  await updateInTerminal(page, dotcrate, "b");
  await previewReturn(page, "a");
  await expect(page.getByTestId("changed")).toContainText("needs review");
  dotcrate.write(gamma, dotcrate.read(gamma) + "edited behind the preview\n");
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(apply(page)).toBeDisabled();
  await go(page, "Sources");
  await expect(source(page, "src-a").getByRole("heading", { name: "This check expired" })).toBeVisible();
});

test("a revision nobody approved needs its review, and one that is gone changes nothing", async ({ page, dotcrate }) => {
  await updateInTerminal(page, dotcrate, "b");
  await previewReturn(page, "a");
  await expect(page.getByTestId("changed")).toContainText("needs review");
  await expect(apply(page)).toBeDisabled();
  await markReviewed(page, "gamma");
  await apply(page).click();
  await expect(notice(page)).toContainText("The source is back at the earlier revision.");
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("a"));
  expect(existsSync(join(dotcrate.home, ".claude/skills/gamma"))).toBe(false);

  // the remote dropped the commit a record names
  const dir = join(dotcrate.home, ".dotcrate/source-history");
  const file = join(dir, readdirSync(dir)[0]!);
  writeFileSync(file, readFileSync(file, "utf8").replaceAll(sha("b"), sha("d")));
  const before = dotcrate.read("dotcrate.lock");
  await previewReturn(page, "d");
  await expect(notice(page)).toContainText("The revision could not be fetched");
  await expect(source(page, "src-a").getByTestId("failed")).toContainText("reference is not a tree");
  expect(dotcrate.read("dotcrate.lock")).toBe(before);
});
