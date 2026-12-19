import { appendFileSync, existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "./dotcrate";

// The install preview (docs/plans/component-first-ui.md, acceptance
// cases 3 and 6): it covers the whole plan and installs only what it showed.

const skill = (name: string, body = "") => `---\nname: ${name}\ndescription: ${name} for tests\n---\n${body}`;

test.describe("a plan over two runtimes", () => {
  test.use({ setup: { files: {
    "skills/alpha/SKILL.md": skill("alpha"),
    "skills/beta/SKILL.md": skill("beta"),
    "skills/gone/SKILL.md": skill("gone"),
    "install.yml": "runtimes:\n  claude:\n    skills: [alpha, gone]\n  codex:\n    skills: [beta]\n",
  } } });

  test("a filtered list still previews and installs every change, removals included", async ({ page, dotcrate }) => {
    const installed = (rel: string) => existsSync(join(dotcrate.home, rel));
    dotcrate.cli("install");
    expect(installed(".claude/skills/gone/SKILL.md")).toBe(true);
    dotcrate.write("install.yml", "runtimes:\n  claude:\n    skills: [alpha]\n  codex:\n    skills: [alpha, beta]\n");
    dotcrate.write("skills/beta/SKILL.md", skill("beta", "changed\n"));
    await page.getByRole("button", { name: "Refresh" }).click();

    // the list shows beta on codex alone
    await page.getByLabel("Destination", { exact: true }).selectOption("codex");
    await page.getByLabel("Search components").fill("beta");
    await expect(page.locator("ul.library").getByRole("listitem")).toHaveCount(1);
    await page.getByRole("button", { name: "Preview install" }).click();
    const preview = page.getByRole("dialog", { name: "Preview install" });
    const entry = (path: string) => preview.locator(".entry", { hasText: path });
    await expect(entry(".claude/skills/gone/SKILL.md")).toContainText("Remove");
    await expect(entry(".claude/skills/alpha/SKILL.md")).toContainText("OK");
    await expect(entry(".codex/skills/alpha/SKILL.md")).toContainText("MISSING");
    await expect(entry(".codex/skills/beta/SKILL.md")).toContainText("DRIFTED");
    await preview.getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");
    expect(installed(".claude/skills/gone/SKILL.md")).toBe(false);
    expect(installed(".codex/skills/alpha/SKILL.md")).toBe(true);
    expect(readFileSync(join(dotcrate.home, ".codex/skills/beta/SKILL.md"), "utf8")).toContain("changed");
  });

  test("an edited file that is deselected stays, and the preview says so", async ({ page, dotcrate }) => {
    dotcrate.cli("install");
    const edited = join(dotcrate.home, ".claude/skills/gone/SKILL.md");
    dotcrate.write("install.yml", "runtimes:\n  claude:\n    skills: []\n  codex:\n    skills: [beta]\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    await page.getByRole("button", { name: "Preview install" }).click();
    const preview = page.getByRole("dialog", { name: "Preview install" });
    const gone = preview.locator(".entry", { hasText: ".claude/skills/gone/SKILL.md" });
    await expect(preview).toContainText("2 removals from all runtimes");
    await expect(gone).toContainText("Remove");

    // the edit comes after the preview, which promised a removal
    appendFileSync(edited, "my edit\n");
    await preview.getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("report")).toContainText("preview it again");
    expect(existsSync(join(dotcrate.home, ".claude/skills/alpha/SKILL.md"))).toBe(true);
    await page.keyboard.press("Escape");
    await expect(preview).toHaveCount(0);

    await page.getByRole("button", { name: "Preview install" }).click();
    await expect(preview).toContainText("1 removal from all runtimes");
    await expect(preview).toContainText("1 deselected entry stays in place");
    await expect(gone).toContainText("Edited: stays, no longer managed");
    await expect(gone).not.toContainText("Remove");
    await preview.getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");
    expect(readFileSync(edited, "utf8")).toContain("my edit");
    expect(existsSync(join(dotcrate.home, ".claude/skills/alpha/SKILL.md"))).toBe(false);
  });

  test("a plan that changed needs a fresh preview before anything is written", async ({ page, dotcrate }) => {
    await page.getByRole("button", { name: "Preview install" }).click();
    const preview = page.getByRole("dialog", { name: "Preview install" });
    await expect(preview).not.toContainText(".codex/skills/alpha");
    // another terminal selects one more component
    dotcrate.write("install.yml", "runtimes:\n  claude:\n    skills: [alpha, gone]\n  codex:\n    skills: [alpha, beta]\n");
    await preview.getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("report")).toContainText("preview it again");
    expect(existsSync(join(dotcrate.home, ".claude/skills"))).toBe(false);
    expect(existsSync(join(dotcrate.home, ".codex/skills"))).toBe(false);

    await page.keyboard.press("Escape");
    await expect(preview).toHaveCount(0);
    await page.getByRole("button", { name: "Preview install" }).click();
    await expect(preview).toContainText(".codex/skills/alpha");
    await preview.getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");
    expect(existsSync(join(dotcrate.home, ".codex/skills/alpha/SKILL.md"))).toBe(true);
  });
});

test.describe("a pending update", () => {
  const gamma = "upstream/src-a/skills/gamma/SKILL.md";
  test.use({ setup: {
    files: {
      [gamma]: skill("gamma", "version one\n"),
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
  } });

  test("leaves the approved current config installable and stays pending", async ({ page, dotcrate }) => {
    await page.getByRole("link", { name: "Review (1)" }).click();
    await page.locator("ul.library").getByRole("button", { name: "Review", exact: true }).click();
    const review = page.getByRole("dialog", { name: "Review" });
    await review.getByRole("button", { name: "Approve src-a/gamma" }).click();
    await expect(review).toContainText("Component approved.");
    await page.keyboard.press("Escape");
    await page.getByRole("link", { name: "Show all components" }).click();

    await page.getByRole("button", { name: "Check for updates" }).click();
    const pending = page.getByRole("button", { name: "Review update" });
    await expect(pending).toBeVisible();
    await page.getByRole("button", { name: "Preview install" }).click();
    await page.getByRole("dialog", { name: "Preview install" }).getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");
    expect(readFileSync(join(dotcrate.home, ".claude/skills/gamma/SKILL.md"), "utf8")).toContain("version one");
    expect(dotcrate.read("dotcrate.lock")).toContain("aaaa");
    await expect(pending).toBeVisible();
  });
});
