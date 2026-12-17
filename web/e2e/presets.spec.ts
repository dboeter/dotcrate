import { existsSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test } from "./dotcrate";

// Presets shared by runtimes (ADR 0022): the page says why a skill is
// included, asks what a change is meant for, and previews every removal.

const skill = (name: string) => `---\nname: ${name}\ndescription: ${name} for tests\n---\n`;
const manifest = `# header kept
presets:
  shared: # both terminals
    - alpha # first
    - beta
runtimes:
  claude:
    skills: preset:shared # everyday
  codex:
    skills: preset:shared
  pi:
    skills: [alpha, gamma]
`;

test.use({ setup: { files: {
  "skills/alpha/SKILL.md": skill("alpha"),
  "skills/beta/SKILL.md": skill("beta"),
  "skills/gamma/SKILL.md": skill("gamma"),
  "install.yml": manifest,
} } });

async function openMatrix(page: Page): Promise<void> {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: "Edit destinations" }).click();
}

test("changing a shared preset names every runtime and previews every removal", async ({ page, dotcrate }) => {
  const installed = (rel: string) => existsSync(join(dotcrate.home, rel));
  dotcrate.cli("install");
  await page.getByRole("button", { name: "Refresh" }).click();
  await openMatrix(page);
  await expect(page.locator(".matrix th.rt", { hasText: "claude" })).toContainText("Preset shared");

  const box = page.getByRole("checkbox", { name: "beta on claude" });
  await box.click();
  const ask = page.getByRole("dialog", { name: "claude uses preset shared" });
  await expect(ask).toContainText("which codex uses too");
  await expect(ask).toContainText("Removes beta from claude and codex.");
  await expect(ask).toContainText("Removes beta from claude only.");
  expect(dotcrate.read("install.yml")).toBe(manifest);

  await ask.getByRole("button", { name: "Change preset for claude and codex" }).click();
  await expect(ask).toHaveCount(0);
  await expect(box).not.toBeChecked();
  await expect(page.getByRole("checkbox", { name: "beta on codex" })).not.toBeChecked();
  await expect.poll(() => dotcrate.read("install.yml")).toBe(manifest.replace("    - beta\n", ""));
  expect(installed(".codex/skills/beta/SKILL.md")).toBe(true);

  await page.getByRole("button", { name: "Preview install" }).click();
  const preview = page.getByRole("dialog", { name: "Preview install" });
  await expect(preview).toContainText("2 removals from all runtimes");
  for (const path of [".claude/skills/beta/SKILL.md", ".codex/skills/beta/SKILL.md"]) {
    await expect(preview.locator(".entry", { hasText: path })).toContainText("Remove");
  }
  await expect(preview).toContainText("Skills: preset shared, also used by codex");
  await preview.getByRole("button", { name: "Install", exact: true }).click();
  await expect(page.getByTestId("notice")).toContainText("Installed.");
  expect(installed(".claude/skills/beta/SKILL.md")).toBe(false);
  expect(installed(".codex/skills/beta/SKILL.md")).toBe(false);
});

test("one runtime gets its own list, and the other keeps the preset", async ({ page, dotcrate }) => {
  dotcrate.cli("install");
  await page.getByRole("button", { name: "Refresh" }).click();
  await page.locator("ul.library").getByRole("button", { name: "beta", exact: true }).click();
  const details = page.getByRole("dialog", { name: /^beta/ });
  await expect(details).toContainText("Selected by: preset shared, also used by codex");
  await details.getByRole("checkbox", { name: /codex/ }).click();
  await page.getByRole("button", { name: "Use own list for codex" }).click();
  await expect(details.getByRole("checkbox", { name: /codex/ })).not.toBeChecked();
  await expect(details.getByRole("checkbox", { name: /claude/ })).toBeChecked();
  await expect.poll(() => dotcrate.read("install.yml")).toBe(manifest.replace("  codex:\n    skills: preset:shared", "  codex:\n    skills: [alpha]"));
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: "Preview install" }).click();
  const preview = page.getByRole("dialog", { name: "Preview install" });
  await expect(preview).toContainText("1 removal from all runtimes");
  await expect(preview.locator(".entry", { hasText: ".codex/skills/beta/SKILL.md" })).toContainText("Remove");
  await expect(preview.locator(".entry", { hasText: ".claude/skills/beta/SKILL.md" })).toContainText("OK");
});

test.describe("a skill whose name two origins share", () => {
  const twin = `presets:\n  shared: [alpha]\nruntimes:\n  claude:\n    skills: preset:shared\n  codex:\n    skills: preset:shared\n`;
  test.use({ setup: { files: {
    "skills/alpha/SKILL.md": skill("alpha"),
    "skills/twin/SKILL.md": skill("twin"),
    "upstream/src-a/skills/twin/SKILL.md": skill("twin"),
    "install.yml": twin,
  } } });

  test("a refused change leaves the runtime on its preset", async ({ page, dotcrate }) => {
    await openMatrix(page);
    await page.getByRole("checkbox", { name: "twin on claude" }).first().click();
    await page.getByRole("button", { name: "Use own list for claude" }).click();
    await expect(page.getByTestId("notice")).toContainText("Give claude its own list failed");
    expect(dotcrate.read("install.yml")).toBe(twin);
    await page.keyboard.press("Escape");
    await expect(page.locator(".matrix th.rt", { hasText: "claude" })).toContainText("Preset shared");
  });
});

test("a runtime takes a preset after its effect is shown", async ({ page, dotcrate }) => {
  await page.getByRole("link", { name: "Runtimes" }).click();
  const presets = page.getByRole("region", { name: "Preset shared" });
  await expect(presets).toContainText("Used by claude and codex");
  const choice = page.getByLabel("Skills of pi", { exact: true });
  await choice.selectOption("shared");
  const change = page.getByRole("group", { name: "Change the skills of pi" });
  await expect(change).toContainText("Adds: beta");
  await expect(change).toContainText("Removes: gamma");
  expect(dotcrate.read("install.yml")).toBe(manifest);
  await change.getByRole("button", { name: "Cancel" }).click();
  await expect(choice).toHaveValue("");
  await choice.selectOption("shared");
  await change.getByRole("button", { name: "Use preset shared" }).click();
  await expect(presets).toContainText("Used by claude, codex and pi");
  await expect.poll(() => dotcrate.read("install.yml")).toBe(manifest.replace("[alpha, gamma]", "preset:shared"));

  // and back: the copy selects the same
  await choice.selectOption("");
  await change.getByRole("button", { name: "Use own list" }).click();
  await expect(presets).toContainText("Used by claude and codex");
  await expect.poll(() => dotcrate.read("install.yml")).toBe(manifest.replace("[alpha, gamma]", "[alpha, beta]"));
});

test("an unrelated edit, a rename and a dismissed question keep the preset", async ({ page, dotcrate }) => {
  await openMatrix(page);
  await page.getByRole("checkbox", { name: "beta on claude" }).click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("checkbox", { name: "beta on claude" })).toBeChecked();
  expect(dotcrate.read("install.yml")).toBe(manifest);

  await page.getByRole("checkbox", { name: "gamma on pi" }).click();
  await expect(page.getByRole("checkbox", { name: "gamma on pi" })).not.toBeChecked();
  // the browser ticks the box at once; the file follows when the server has saved
  const edited = manifest.replace("[alpha, gamma]", "[alpha]");
  await expect.poll(() => dotcrate.read("install.yml")).toBe(edited);

  await page.locator(".matrix").getByRole("button", { name: "alpha", exact: true }).click();
  const details = page.getByRole("dialog", { name: /^alpha/ });
  await details.getByLabel("Installed name").fill("alpha-2");
  await details.getByRole("button", { name: "Set", exact: true }).click();
  await expect(page.getByRole("dialog", { name: /^alpha-2/ })).toBeVisible();
  const text = dotcrate.read("install.yml");
  expect(text).toContain("    - alpha-2 # first\n    - beta\n");
  expect(text.match(/preset:shared/g)).toHaveLength(2);
});

test("on a phone the presets fit the screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => (location.hash = "#runtimes"));
  await expect(page.getByRole("region", { name: "Preset shared" })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});
