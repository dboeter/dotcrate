import { appendFileSync, existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator } from "@playwright/test";
import { expect, test } from "./dotcrate";
import { approveOnly, change, changesOn, check, dock, go, install, installShown, notice, rows, slot, source, twice, waits } from "./steps";

// The install preview (docs/plans/component-first-ui.md, acceptance
// cases 3 and 6): it lists every change of the whole plan and nothing else,
// and installs only what it showed.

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
    await page.getByLabel("Runtime", { exact: true }).selectOption("codex");
    await page.getByLabel("Search components").fill("beta");
    await expect(rows(page)).toHaveCount(1);
    await expect(dock(page)).toContainText("The next install adds 1 component, changes 1 and removes 1.");
    await dock(page).getByRole("link", { name: "Preview install" }).click();
    await expect(change(page, "claude", "gone")).toContainText("Comes out");
    await expect(change(page, "codex", "alpha")).toContainText("Goes in");
    await expect(change(page, "codex", "beta")).toContainText("Changes");
    await expect(change(page, "codex", "beta")).toContainText("SKILL.md");
    await expect(change(page, "codex", "beta")).toContainText("replaced, after a backup");
    // what stays as it is, the skill index too, has no line, only a count
    await expect(changesOn(page, "claude").getByTestId("change")).toHaveCount(1);
    await expect(changesOn(page, "codex").getByTestId("change")).toHaveCount(2);
    await expect(page.getByText(/^2 other files stay as they are\./)).toBeVisible();
    await installShown(page);
    expect(installed(".claude/skills/gone/SKILL.md")).toBe(false);
    expect(installed(".codex/skills/alpha/SKILL.md")).toBe(true);
    expect(readFileSync(join(dotcrate.home, ".codex/skills/beta/SKILL.md"), "utf8")).toContain("changed");
  });

  test("a file where no runtime looks any more has a place of its own, with its whole path", async ({ page, dotcrate }) => {
    // as if an earlier version had installed gone somewhere else
    dotcrate.cli("install");
    const at = (rel: string) => join(dotcrate.home, rel);
    mkdirSync(at(".claude/former"));
    renameSync(at(".claude/skills/gone"), at(".claude/former/gone"));
    const record = at(".dotcrate/state.json");
    writeFileSync(record, readFileSync(record, "utf8").replaceAll("/.claude/skills/gone/", "/.claude/former/gone/"));
    await page.getByRole("button", { name: "Refresh" }).click();

    await expect(dock(page)).toContainText("The next install adds 1 component and removes 1 file outside your runtimes.");
    await go(page, "Install");
    const outside = changesOn(page, "Files outside your runtimes");
    await expect(outside).toContainText("~/.claude/former/gone/SKILL.md");
    await expect(outside).toContainText("Comes out");
    await page.getByRole("link", { name: /^All files/ }).click();
    await expect(page.getByRole("region", { name: "Files outside your runtimes" })).toContainText("~/.claude/former/gone/SKILL.md");

    await install(page);
    expect(existsSync(at(".claude/former/gone/SKILL.md"))).toBe(false);
    expect(existsSync(at(".claude/skills/gone/SKILL.md"))).toBe(true);
  });

  test("a place that install cannot write to is what comes next, not an install that would fail", async ({ page, dotcrate }) => {
    const taken = join(dotcrate.home, ".claude/skills/alpha/SKILL.md");
    mkdirSync(taken, { recursive: true });
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(dock(page)).toContainText("1 file stops the next install.");
    await expect(waits(page, "Install")).toHaveText("1 error");
    await expect(slot(page, "alpha", "claude")).toHaveAttribute("title", "Stops the install");
    await dock(page).getByRole("link", { name: "See the file" }).click();
    await expect(change(page, "claude", "alpha")).toContainText("Stops the install");
    await expect(dock(page).getByRole("button", { name: /^Install/ })).toHaveCount(0);

    rmSync(taken, { recursive: true });
    await dock(page).getByRole("button", { name: "Check again" }).click();
    await installShown(page);
    expect(readFileSync(taken, "utf8")).toContain("name: alpha");
  });

  test("an edited file that is deselected stays, and the preview says so", async ({ page, dotcrate }) => {
    dotcrate.cli("install");
    const edited = join(dotcrate.home, ".claude/skills/gone/SKILL.md");
    const alpha = join(dotcrate.home, ".claude/skills/alpha/SKILL.md");
    dotcrate.write("install.yml", "runtimes:\n  claude:\n    skills: []\n  codex:\n    skills: [beta]\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    await go(page, "Install");
    const gone = change(page, "claude", "gone");
    await expect(change(page, "claude", "alpha")).toContainText("Comes out");
    await expect(gone).toContainText("Comes out");
    await expect(gone).toContainText("removed");

    // the edit comes after the preview, which promised a removal
    appendFileSync(edited, "my edit\n");
    await dock(page).getByRole("button", { name: "Install", exact: true }).click();
    await expect(notice(page)).toContainText("Nothing was installed, because the plan changed after you opened it.");
    expect(existsSync(alpha)).toBe(true);
    await expect(gone).toContainText("Stays");
    await expect(gone).toContainText("edited, so it stays, no longer managed");
    await expect(gone).not.toContainText("Comes out");
    await dock(page).getByRole("button", { name: "Show the new plan" }).click();
    await installShown(page);
    expect(readFileSync(edited, "utf8")).toContain("my edit");
    expect(existsSync(alpha)).toBe(false);
  });

  test("a file that somebody already deleted is no change for its runtime", async ({ page, dotcrate }) => {
    dotcrate.cli("install");
    rmSync(join(dotcrate.home, ".claude/skills/gone"), { recursive: true });
    dotcrate.write("install.yml", "runtimes:\n  claude:\n    skills: [alpha]\n  codex:\n    skills: [beta]\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(dock(page)).toContainText("The next install only tidies its records.");
    await expect(waits(page, "Install")).toHaveCount(0);
    await go(page, "Runtimes");
    await expect(page.getByRole("region", { name: "claude", exact: true })).toContainText("Up to date");
  });

  test("a plan that changed has to be shown again before anything is written", async ({ page, dotcrate }) => {
    const button = dock(page).getByRole("button", { name: "Install", exact: true });
    await go(page, "Install");
    await expect(change(page, "claude", "alpha")).toBeVisible();
    await expect(change(page, "codex", "alpha")).toHaveCount(0);
    // another terminal selects one more component
    dotcrate.write("install.yml", "runtimes:\n  claude:\n    skills: [alpha, gone]\n  codex:\n    skills: [alpha, beta]\n");
    await button.click();
    await expect(notice(page)).toContainText("Nothing was installed");
    await expect(page.getByTestId("report")).toHaveCount(0);
    expect(existsSync(join(dotcrate.home, ".claude/skills"))).toBe(false);
    expect(existsSync(join(dotcrate.home, ".codex/skills"))).toBe(false);

    await expect(change(page, "codex", "alpha")).toBeVisible();
    await expect(dock(page)).toContainText("The plan changed after you opened it.");
    await expect(button).toHaveCount(0);
    // each button goes away when it is used, and the keyboard goes where the work is
    await dock(page).getByRole("button", { name: "Show the new plan" }).press("Enter");
    await expect(page.locator("main")).toBeFocused();
    await expect(button).toBeEnabled();
    await button.press("Enter");
    await expect(notice(page)).toContainText("Installed.");
    await expect(dock(page)).toBeFocused();
    expect(existsSync(join(dotcrate.home, ".codex/skills/alpha/SKILL.md"))).toBe(true);
  });

  test("an uninstall started here is the reader's own change, and a double click on it installs nothing", async ({ page, dotcrate }) => {
    const installed = () => existsSync(join(dotcrate.home, ".claude/skills/alpha/SKILL.md"));
    const uninstall = async (click: (button: Locator) => Promise<void>) => {
      await page.getByRole("button", { name: "More actions" }).click();
      await page.getByRole("menuitem", { name: "Uninstall…" }).click();
      await click(dock(page).getByRole("button", { name: "Uninstall" }));
      await expect(notice(page)).toContainText("Uninstalled.");
      expect(installed()).toBe(false);
    };
    await install(page);
    await uninstall((button) => button.click());
    await expect(dock(page)).toContainText("The next install adds 3 components.");
    await installShown(page);
    expect(installed()).toBe(true);
    await uninstall((button) => twice(page, button));
    await page.waitForTimeout(300);
    expect(installed()).toBe(false);
  });

  test("a double click on Adopt or Restore is about one file, also when the list moves", async ({ page, dotcrate }) => {
    await install(page);
    const file = (name: string) => join(dotcrate.home, `.claude/skills/${name}/SKILL.md`);
    for (const name of ["alpha", "gone"]) appendFileSync(file(name), "my edit\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    const adopt = page.getByRole("button", { name: "Adopt" });
    await expect(adopt).toHaveCount(2);
    await twice(page, adopt.first());
    await page.waitForTimeout(300);
    await expect(notice(page)).toContainText("Copied into your config, as skills/alpha/SKILL.md.");
    await expect(adopt).toHaveCount(1);
    expect(dotcrate.read("skills/gone/SKILL.md")).not.toContain("my edit");

    // a restore adds the file it replaces on top, so the next click would undo it
    appendFileSync(file("alpha"), "a later edit\n");
    dotcrate.cli("install");
    await page.getByRole("button", { name: "Refresh" }).click();
    await page.getByRole("link", { name: /^All files/ }).click();
    await changesOn(page, "claude").locator("summary", { hasText: "alpha" }).click();
    await page.getByRole("button", { name: "Backups" }).first().click();
    const backups = page.getByRole("dialog", { name: /^Backups/ });
    await expect(backups.getByRole("listitem")).toHaveCount(1);
    await twice(page, backups.getByRole("button", { name: "Restore" }));
    await page.waitForTimeout(300);
    await expect(backups.getByRole("listitem")).toHaveCount(2);
    expect(readFileSync(file("alpha"), "utf8")).toContain("a later edit");
  });

  test("an edited installed file can go back into the config, or come back from its backup", async ({ page, dotcrate }) => {
    dotcrate.cli("install");
    const installed = join(dotcrate.home, ".claude/skills/alpha/SKILL.md");
    appendFileSync(installed, "my edit\n");
    // one more edit, of a file that changed in the config too, and a change of the config alone
    appendFileSync(join(dotcrate.home, ".claude/skills/gone/SKILL.md"), "an edit that Adopt cannot take\n");
    dotcrate.write("skills/gone/SKILL.md", skill("gone", "a new line\n"));
    dotcrate.write("skills/beta/SKILL.md", skill("beta", "a new line\n"));
    await page.getByRole("button", { name: "Refresh" }).click();
    await go(page, "Install");
    const [alpha, both, beta] = [change(page, "claude", "alpha"), change(page, "claude", "gone"), change(page, "codex", "beta")];
    await expect(page.getByText("2 installed files were edited in a runtime, and the next install replaces them.")).toBeVisible();
    for (const it of [alpha, both]) await expect(it).toContainText("edited, and replaced after a backup");
    await expect(beta).toContainText("replaced, after a backup");
    await expect(beta).not.toContainText("edited");
    for (const it of [both, beta]) await expect(it.getByRole("button", { name: "Adopt" })).toHaveCount(0);
    await alpha.getByRole("button", { name: "Compare" }).click();
    await expect(alpha.locator(".line.del", { hasText: "my edit" })).toBeVisible();
    await alpha.getByRole("button", { name: "Adopt" }).click();
    await expect(notice(page)).toContainText("Copied into your config, as skills/alpha/SKILL.md.");
    await expect(alpha).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Adopt" })).toHaveCount(0);
    expect(dotcrate.read("skills/alpha/SKILL.md")).toContain("my edit");

    // the next edit is replaced, and its backup brings it back
    appendFileSync(installed, "a second edit\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(alpha).toContainText("edited, and replaced after a backup");
    await dock(page).getByRole("button", { name: "Show the new plan" }).click();
    await installShown(page);
    expect(readFileSync(installed, "utf8")).not.toContain("a second edit");
    await page.getByRole("link", { name: /^All files/ }).click();
    await changesOn(page, "claude").locator("summary", { hasText: "alpha" }).click();
    await page.getByRole("button", { name: "Backups" }).first().click();
    const backups = page.getByRole("dialog", { name: /^Backups/ });
    await expect(backups.getByRole("listitem")).toHaveCount(1);
    await backups.getByRole("button", { name: "Compare" }).click();
    await expect(backups.locator(".line", { hasText: "a second edit" })).toBeVisible();
    await backups.getByRole("button", { name: "Restore" }).click();
    await expect(notice(page)).toContainText(/^Restored the version of /);
    expect(readFileSync(installed, "utf8")).toContain("a second edit");
    // the replaced file is one more backup, and the config did not change
    await expect(backups.getByRole("listitem")).toHaveCount(2);
    expect(dotcrate.read("skills/alpha/SKILL.md")).not.toContain("a second edit");
  });
});

test.describe("a large library", () => {
  const names = Array.from({ length: 30 }, (_, i) => `skill-${String(i).padStart(2, "0")}`);
  test.use({ setup: { files: {
    ...Object.fromEntries(names.map((n) => [`skills/${n}/SKILL.md`, skill(n)])),
    "install.yml": "runtimes:\n  claude:\n    skills: all\n",
  } } });

  test("a first install is one list of names, and a later one shows only its one change", async ({ page, dotcrate }) => {
    await go(page, "Install");
    await expect(changesOn(page, "claude")).toContainText("30 skills go in");
    await expect(changesOn(page, "claude").getByTestId("change")).toHaveCount(30);
    await installShown(page);
    dotcrate.write("skills/skill-07/SKILL.md", skill("skill-07", "one more line\n"));
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(dock(page)).toContainText("The plan changed after you opened it.");
    await expect(changesOn(page, "claude").getByTestId("change")).toHaveCount(1);
    await expect(change(page, "claude", "skill-07")).toContainText("Changes");
    await expect(page.getByText(/^30 other files stay as they are\./)).toBeVisible();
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
    await approveOnly(page, "src-a/gamma");
    await check(page);
    const pending = source(page, "src-a").getByRole("link", { name: "Review update" });
    await expect(pending).toBeVisible();
    await install(page);
    expect(readFileSync(join(dotcrate.home, ".claude/skills/gamma/SKILL.md"), "utf8")).toContain("version one");
    expect(dotcrate.read("dotcrate.lock")).toContain("aaaa");
    await go(page, "Sources");
    await expect(pending).toBeVisible();
  });
});
