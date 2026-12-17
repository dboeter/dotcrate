import { existsSync, readFileSync, symlinkSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test } from "./dotcrate";

// The review queue and the destination views of the Components screen
// (docs/plans/component-first-ui.md, acceptance cases 2, 6 and 7).

const skill = (name: string, body = "") => `---\nname: ${name}\ndescription: ${name} for tests\n---\n${body}`;
const sourcesYML = (...names: string[]) =>
  "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n" +
  names.map((n) => `      - path: ${n}\n        git: {url: https://example.com/${n}, ref: v1}\n`).join("");
const lockYML = (...names: string[]) =>
  "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n" +
  names.map((n) => `      - path: ${n}\n        git: {sha: aaaa}\n`).join("");

const rows = (page: Page) => page.locator("ul.library").getByRole("listitem");
const reviewLink = (page: Page) => page.getByRole("link", { name: /^Review \(/ });
const preview = (page: Page) => page.getByRole("button", { name: "Preview install" });

async function approveOpen(page: Page, key: string): Promise<void> {
  const dialog = page.getByRole("dialog", { name: "Review" });
  await dialog.getByRole("button", { name: `Approve ${key}` }).click();
  await expect(dialog).toContainText("Component approved.");
  await page.keyboard.press("Escape");
}

test.describe("one name from two sources", () => {
  test.use({ setup: { files: {
    "upstream/src-a/skills/gamma/SKILL.md": skill("gamma", "from a\n"),
    "upstream/src-b/skills/gamma/SKILL.md": skill("gamma", "from b\n"),
    "sources.yml": sourcesYML("src-a", "src-b"),
    "dotcrate.lock": lockYML("src-a", "src-b"),
    "install.yml": "overrides:\n  src-b/gamma: gamma-b\nruntimes:\n  claude:\n    skills: all\n  codex:\n    skills: [gamma-b]\n",
  } } });

  test("each has its own review, and a rename adds none", async ({ page, dotcrate }) => {
    await page.getByRole("link", { name: "Review (2)" }).click();
    await expect(rows(page)).toHaveCount(2);
    const a = rows(page).filter({ hasText: "src-a" });
    const b = rows(page).filter({ hasText: "src-b" });
    await expect(b).toContainText("originally gamma");

    // a rename changes the shown name only
    await b.getByRole("button", { name: "gamma-b", exact: true }).click();
    const inspector = page.getByRole("dialog", { name: /^gamma-b:/ });
    await inspector.getByRole("textbox", { name: "Installed name" }).fill("gamma-two");
    await inspector.getByRole("button", { name: "Set", exact: true }).click();
    await expect.poll(() => dotcrate.read("install.yml")).toContain("src-b/gamma: gamma-two");
    await page.keyboard.press("Escape");
    await expect(b.getByRole("button", { name: "gamma-two", exact: true })).toBeVisible();
    await expect(rows(page)).toHaveCount(2);
    await expect(page.getByRole("link", { name: "Review (2)" })).toBeVisible();

    // approving one leaves the other, also when both ship the same name
    await b.getByRole("button", { name: "Review" }).click();
    const dialog = page.getByRole("dialog", { name: "Review" });
    await dialog.getByRole("button", { name: "Expand all" }).click();
    await expect(dialog).toContainText("from b");
    await expect(dialog).not.toContainText("from a");
    await approveOpen(page, "src-b/gamma");
    await expect(page.getByRole("link", { name: "Review (1)" })).toBeVisible();
    await expect(rows(page)).toHaveCount(1);
    await expect(a).toBeVisible();
    await a.getByRole("button", { name: "Review" }).click();
    await approveOpen(page, "src-a/gamma");
    await expect(reviewLink(page)).toHaveCount(0);

    // a rename of an approved component asks for no new review
    await page.getByRole("link", { name: "Show all components" }).click();
    await b.getByRole("button", { name: "gamma-two", exact: true }).click();
    const renamed = page.getByRole("dialog", { name: /^gamma-two:/ });
    await renamed.getByRole("textbox", { name: "Installed name" }).fill("gamma-three");
    await renamed.getByRole("button", { name: "Set", exact: true }).click();
    await expect.poll(() => dotcrate.read("install.yml")).toContain("src-b/gamma: gamma-three");
    await page.keyboard.press("Escape");
    await expect(preview(page)).toBeVisible();
    await expect(reviewLink(page)).toHaveCount(0);
  });
});

test.describe("details of a component", () => {
  test.use({ setup: { files: {
    "skills/alpha/SKILL.md": skill("alpha"),
    "upstream/src-a/skills/gamma/SKILL.md": skill("gamma"),
    "sources.yml": sourcesYML("src-a"),
    "dotcrate.lock": lockYML("src-a"),
    "install.yml": "runtimes:\n  claude:\n    skills: [alpha]\n  codex:\n    skills: []\n",
  } } });

  test("only clearing the last destination removes the review a selection added", async ({ page }) => {
    await expect(preview(page)).toBeVisible();
    await page.getByRole("button", { name: "gamma", exact: true }).click();
    const inspector = page.getByRole("dialog", { name: /^gamma:/ });
    const claude = inspector.getByRole("checkbox", { name: "claude" });
    const codex = inspector.getByRole("checkbox", { name: "codex" });
    await expect(inspector).toContainText("Needs review");
    await expect(inspector).not.toContainText("This blocks install.");

    await claude.check();
    // the saved selection shows its consequence where it was made
    await expect(inspector).toContainText("This blocks install.");
    await codex.check();
    await expect(page.locator(".nav .badge.warn")).toHaveText("1");
    await claude.uncheck();
    await expect(claude).not.toBeChecked();
    await expect(inspector).toContainText("This blocks install.");
    await expect(page.locator(".nav .badge.warn")).toHaveText("1");
    await codex.uncheck();
    await expect(inspector).not.toContainText("This blocks install.");
    await expect(page.locator(".nav .badge.warn")).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(preview(page)).toBeVisible();
  });

  test("a refused review gives its reason in the details and stays in the count", async ({ page, dotcrate }) => {
    symlinkSync("SKILL.md", join(dotcrate.config, "upstream/src-a/skills/gamma/link.md"));
    await page.getByRole("button", { name: "Refresh" }).click();
    await page.getByRole("button", { name: "gamma", exact: true }).click();
    const inspector = page.getByRole("dialog", { name: /^gamma:/ });
    await inspector.getByRole("checkbox", { name: "claude" }).check();
    await expect(inspector).toContainText("Cannot be approved. This blocks install.");
    await expect(inspector).toContainText("link.md");
    await page.keyboard.press("Escape");
    // the link is a check error too, which the toolbar names first; the
    // refused component stays in the review count and opens from its row
    await expect(page.getByRole("link", { name: "Fix errors" })).toBeVisible();
    await expect(page.locator(".nav .badge.warn")).toHaveText("1");
    await rows(page).getByRole("button", { name: "Review refusal" }).click();
    const dialog = page.getByRole("dialog", { name: "Review" });
    await expect(dialog).toContainText("Cannot be approved");
    await expect(dialog.getByRole("button", { name: /^Approve/ })).toHaveCount(0);
  });

  test("an own component goes from selection to install without a review, and its drift opens its files", async ({ page, dotcrate }) => {
    const alpha = rows(page).filter({ hasText: "alpha" });
    await alpha.getByRole("button", { name: "alpha", exact: true }).click();
    const inspector = page.getByRole("dialog", { name: /^alpha:/ });
    await expect(inspector).toContainText("Own component, no review needed");
    await inspector.getByRole("checkbox", { name: "codex" }).check();
    await expect.poll(() => dotcrate.read("install.yml")).toMatch(/codex:\s+skills: \[alpha\]/);
    await page.keyboard.press("Escape");
    await expect(reviewLink(page)).toHaveCount(0);
    await preview(page).click();
    await page.getByRole("dialog", { name: "Preview install" }).getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");
    const installed = join(dotcrate.home, ".claude/skills/alpha/SKILL.md");
    expect(existsSync(installed)).toBe(true);
    await expect(alpha).not.toContainText("files differ");

    // one runtime's copy changes: only that destination is flagged
    dotcrate.write("../home/.claude/skills/alpha/SKILL.md", readFileSync(installed, "utf8") + "edited in place\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(alpha.getByRole("button", { name: /files differ/ })).toHaveCount(1);
    await alpha.getByRole("button", { name: "claude · files differ" }).click();
    await expect(inspector).toContainText("DRIFTED");
    await inspector.locator(".dest-list li", { hasText: "DRIFTED" }).getByRole("button").click();
    await expect(page.getByRole("dialog", { name: /^File diff/ })).toContainText("edited in place");
  });
});

test.describe("an update made in a terminal", () => {
  test.use({ setup: {
    files: {
      "upstream/src-a/skills/gamma/SKILL.md": skill("gamma", "version one\n"),
      "sources.yml": sourcesYML("src-a"),
      "dotcrate.lock": lockYML("src-a"),
      "install.yml": "runtimes:\n  claude:\n    skills: all\n",
    },
    vendir: [
      "set -eu",
      'echo run >>"$HOME/vendir-runs"',
      "sed -i 's/sha: aaaa/sha: ffffffffffffffffffffffffffffffffffffffff/' dotcrate.lock",
      "mkdir -p upstream/src-a/skills/gamma",
      "printf '%s\\n' '---' 'name: gamma' 'description: gamma for tests' '---' 'version two' >upstream/src-a/skills/gamma/SKILL.md",
    ].join("\n"),
  } });

  test("opens in the review queue and is approved without a second fetch", async ({ page, dotcrate }) => {
    await page.getByRole("link", { name: "Review (1)" }).click();
    await rows(page).getByRole("button", { name: "Review" }).click();
    await approveOpen(page, "src-a/gamma");
    await expect(reviewLink(page)).toHaveCount(0);

    dotcrate.cli("update");
    const runs = () => readFileSync(join(dotcrate.home, "vendir-runs"), "utf8");
    expect(runs()).toBe("run\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    await page.getByRole("link", { name: "Review (1)" }).click();
    await rows(page).getByRole("button", { name: "Review" }).click();
    const dialog = page.getByRole("dialog", { name: "Review" });
    await expect(dialog).toContainText("Changes since approved snapshot");
    await dialog.getByRole("button", { name: "Expand all" }).click();
    await expect(dialog.locator(".line.del", { hasText: "version one" })).toBeVisible();
    await expect(dialog.locator(".line.add", { hasText: "version two" })).toBeVisible();
    await approveOpen(page, "src-a/gamma");
    await expect(reviewLink(page)).toHaveCount(0);
    await expect(preview(page)).toBeVisible();
    expect(runs()).toBe("run\n");
  });
});
