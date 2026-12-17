import { existsSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test, type DotCrate, type Setup } from "./dotcrate";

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

async function approve(page: Page): Promise<void> {
  await page.getByRole("link", { name: "Review (1)" }).click();
  await page.locator("ul.library").getByRole("button", { name: "Review" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Approve src-a/gamma" }).click();
  await expect(page.getByRole("dialog")).toContainText("Component approved.");
  await page.keyboard.press("Escape");
}

async function install(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Preview install" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Install", exact: true }).click();
  await expect(page.getByTestId("notice")).toContainText("Installed.");
}

/** Moves src-a to the commit c… as a person in another terminal would. */
async function updateInTerminal(page: Page, dotcrate: DotCrate, c: string): Promise<void> {
  writeFileSync(join(dotcrate.home, "rev"), sha(c));
  dotcrate.cli("update", "src-a");
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByRole("link", { name: "Review (1)" })).toBeVisible();
}

async function previewReturn(page: Page, c: string) {
  await page.getByRole("link", { name: "Sources" }).click();
  await page.getByRole("button", { name: "History of src-a" }).click();
  const history = page.getByRole("dialog", { name: "Source history" });
  await expect(history).toContainText("Restoring a backup in Files is different");
  await history.getByRole("button", { name: `Preview return to ${sha(c).slice(0, 10)}` }).click();
  return page.getByRole("dialog", { name: "Return to an earlier revision" });
}

test("an approved revision comes back without a new review, and the runtime waits for install", async ({ page, dotcrate }) => {
  await approve(page);
  await install(page);
  await updateInTerminal(page, dotcrate, "b");
  await approve(page);
  await install(page);
  expect(installed(dotcrate)).toContain(sha("b"));

  let panel = await previewReturn(page, "a");
  await expect(panel).toContainText(`${sha("b")} → ${sha("a")}`);
  await expect(panel).toContainText("claude · approved");
  await expect(panel.getByRole("button", { name: "Postpone" })).toHaveCount(0);
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("b"));

  // cancelling leaves everything where it was
  await panel.getByRole("button", { name: "Discard update" }).click();
  await expect(panel).toHaveCount(0);
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("b"));
  expect(dotcrate.read(gamma)).toContain(sha("b"));

  panel = await previewReturn(page, "a");
  await panel.getByLabel(/^Reason/).fill("b broke it");
  await panel.getByRole("button", { name: "Return to this revision" }).click();
  await expect(panel).toHaveCount(0);
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("a"));
  expect(dotcrate.read(gamma)).toContain(sha("a"));
  expect(installed(dotcrate)).toContain(sha("b"));
  await install(page);
  expect(installed(dotcrate)).toContain(sha("a"));

  await page.getByRole("link", { name: "Sources" }).click();
  await page.getByRole("button", { name: "History of src-a" }).click();
  const newest = page.getByRole("dialog", { name: "Source history" }).locator("ol > li").first();
  await expect(newest).toContainText("Return to an earlier revision");
  await expect(newest).toContainText("b broke it");
});

test("a revision nobody approved needs its review, and one that is gone changes nothing", async ({ page, dotcrate }) => {
  await updateInTerminal(page, dotcrate, "b");
  const panel = await previewReturn(page, "a");
  const apply = panel.getByRole("button", { name: "Return to this revision" });
  await expect(panel).toContainText("needs review");
  await expect(apply).toBeDisabled();
  await panel.getByRole("button", { name: "Review next" }).click();
  await panel.getByRole("button", { name: "Mark reviewed" }).click();
  await apply.click();
  await expect(panel).toHaveCount(0);
  expect(dotcrate.read("dotcrate.lock")).toContain(sha("a"));
  expect(existsSync(join(dotcrate.home, ".claude/skills/gamma"))).toBe(false);

  // the remote dropped the commit a record names
  const dir = join(dotcrate.home, ".dotcrate/source-history");
  const file = join(dir, readdirSync(dir)[0]!);
  writeFileSync(file, readFileSync(file, "utf8").replaceAll(sha("b"), sha("d")));
  const before = dotcrate.read("dotcrate.lock");
  await previewReturn(page, "d");
  await expect(page.getByTestId("notice")).toContainText("The revision could not be fetched");
  await expect(page.getByRole("region", { name: "Failed checks" })).toContainText("reference is not a tree");
  expect(dotcrate.read("dotcrate.lock")).toBe(before);
});
