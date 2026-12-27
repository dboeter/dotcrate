import { chmodSync, existsSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test, type Setup } from "./dotcrate";
import { approve, approveOnly, check, dock, go, markReviewed, notice, source, waits } from "./steps";

// Staged updates on the page when something changes behind a review
// (docs/plans/component-first-ui.md, acceptance cases 3 and 5).

const gamma = "upstream/src-a/skills/gamma/SKILL.md";
const setup: Setup = {
  files: {
    [gamma]: "---\nname: gamma\ndescription: gamma for tests\n---\nversion one\n",
    "sources.yml":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: https://example.com/a, ref: v1}\n",
    "dotcrate.lock":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {sha: aaaa}\n",
    "install.yml": "runtimes:\n  claude:\n    skills: all\n",
  },
  vendir: [
    "set -eu",
    "sed -i 's/sha: aaaa/sha: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/' dotcrate.lock",
    "mkdir -p upstream/src-a/skills/gamma",
    `printf '%s\\n' '---' 'name: gamma' 'description: gamma for tests' '---' 'version two' >${gamma}`,
  ].join("\n"),
};

test.use({ setup });

const apply = (page: Page) => dock(page).getByRole("button", { name: "Update source" });

/** Checks for updates and marks gamma's change reviewed; the update stays on screen. */
async function reviewUpdate(page: Page): Promise<void> {
  await check(page);
  await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
  await markReviewed(page, "gamma");
  await expect(apply(page)).toBeEnabled();
}

const finds: Record<string, (page: Page) => Promise<void>> = {
  "opening the review again": async (page) => {
    await page.getByRole("link", { name: "Back to sources" }).click();
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
  },
  "Update source": (page) => apply(page).click(),
};

for (const [how, find] of Object.entries(finds)) {
  test(`a config edited after the review expires the update when ${how} finds it`, async ({ page, dotcrate }) => {
    await approveOnly(page, "src-a/gamma");
    await reviewUpdate(page);
    const lock = dotcrate.read("dotcrate.lock");
    const before = dotcrate.read(gamma);
    dotcrate.write(gamma, before + "edited behind the review\n");
    await find(page);
    await expect(dock(page)).toContainText("This check expired, because the config changed after it.");
    await expect(apply(page)).toBeDisabled();
    expect(dotcrate.read("dotcrate.lock")).toBe(lock);
    await go(page, "Sources");
    await expect(source(page, "src-a")).toContainText("This check expired");

    // a new check asks for a new review
    dotcrate.write(gamma, before);
    await page.getByRole("button", { name: "Refresh" }).click();
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    await expect(dock(page)).toContainText("1 component needs your review before the source can move.");
    await expect(apply(page)).toBeDisabled();
    await markReviewed(page, "gamma");
    await apply(page).click();
    await expect(notice(page)).toContainText("Source updated. Your runtimes are unchanged.");
    expect(dotcrate.read("dotcrate.lock")).toContain("bbbb");
  });
}

test("an apply that cannot write the ledger shows the approval it left open", async ({ page, dotcrate }) => {
  await approveOnly(page, "src-a/gamma");
  await reviewUpdate(page);
  const ledger = join(dotcrate.config, "dotcrate.vetted");
  chmodSync(ledger, 0o444);
  await apply(page).click();
  await expect(page.getByTestId("report")).toContainText("record the approval of src-a/gamma");
  // the state on screen is the one on disk: the pin moved, nobody approved
  expect(dotcrate.read("dotcrate.lock")).toContain("bbbb");
  await page.keyboard.press("Escape");
  await go(page, "Components");
  await expect(waits(page, "Components")).toHaveText("1 needs review");
  await expect(dock(page).getByRole("link", { name: "Preview install" })).toHaveCount(0);
  expect(existsSync(join(dotcrate.home, ".claude/skills/gamma"))).toBe(false);

  chmodSync(ledger, 0o644);
  await dock(page).getByRole("link", { name: "Review 1" }).click();
  await approve(page, "src-a/gamma");
  await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
});
