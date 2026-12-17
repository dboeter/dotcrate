import { chmodSync, existsSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test, type Setup } from "./dotcrate";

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

async function approveCurrent(page: Page): Promise<void> {
  await page.getByRole("link", { name: "Review (1)" }).click();
  await page.locator("ul.library").getByRole("button", { name: "Review" }).click();
  const dialog = page.getByRole("dialog", { name: "Review" });
  await dialog.getByRole("button", { name: "Approve src-a/gamma" }).click();
  await expect(dialog).toContainText("Component approved.");
  await page.keyboard.press("Escape");
  await page.getByRole("link", { name: "Show all components" }).click();
}

/** Checks for updates and marks gamma's change reviewed; the panel stays open. */
async function reviewUpdate(page: Page) {
  await page.getByRole("button", { name: "Check for updates" }).click();
  await page.getByRole("button", { name: "Review update" }).click();
  const panel = page.getByRole("dialog", { name: "Update source" });
  await panel.getByRole("button", { name: "Mark reviewed" }).click();
  await expect(panel.getByRole("button", { name: "Update source" })).toBeEnabled();
  return panel;
}

for (const found of ["Review update", "Update source"]) {
  test(`a config edited after the review expires the update when ${found} finds it`, async ({ page, dotcrate }) => {
    await approveCurrent(page);
    const panel = await reviewUpdate(page);
    const lock = dotcrate.read("dotcrate.lock");
    const before = dotcrate.read(gamma);
    dotcrate.write(gamma, before + "edited behind the review\n");
    await panel.getByRole("button", { name: found }).click();
    await expect(panel).toContainText("This check expired.");
    await expect(panel).toContainText("needs review");
    await expect(panel.getByRole("button", { name: "Update source" })).toBeDisabled();
    expect(dotcrate.read("dotcrate.lock")).toBe(lock);

    // a new check asks for a new review
    dotcrate.write(gamma, before);
    await page.keyboard.press("Escape");
    if (await panel.count()) await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Refresh" }).click();
    await page.getByRole("button", { name: "Check for updates" }).click();
    await page.getByRole("button", { name: "Review update" }).click();
    await expect(panel).not.toContainText("This check expired.");
    await expect(panel.getByRole("button", { name: "Update source" })).toBeDisabled();
    await panel.getByRole("button", { name: "Mark reviewed" }).click();
    await panel.getByRole("button", { name: "Update source" }).click();
    await expect(panel).toHaveCount(0);
    expect(dotcrate.read("dotcrate.lock")).toContain("bbbb");
  });
}

test("an apply that cannot write the ledger shows the approval it left open", async ({ page, dotcrate }) => {
  await approveCurrent(page);
  const panel = await reviewUpdate(page);
  const ledger = join(dotcrate.config, "dotcrate.vetted");
  chmodSync(ledger, 0o444);
  await panel.getByRole("button", { name: "Update source" }).click();
  await expect(page.getByTestId("report")).toContainText("record the approval of src-a/gamma");
  // the state on screen is the one on disk: the pin moved, nobody approved
  expect(dotcrate.read("dotcrate.lock")).toContain("bbbb");
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("link", { name: "Review (1)" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Preview install" })).toHaveCount(0);
  expect(existsSync(join(dotcrate.home, ".claude/skills/gamma"))).toBe(false);

  chmodSync(ledger, 0o644);
  await approveCurrent(page);
  await expect(page.getByRole("button", { name: "Preview install" })).toBeVisible();
});
