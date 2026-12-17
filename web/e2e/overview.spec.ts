import { expect, test } from "./dotcrate";

test("opens on Components, shows drift status, and install brings files in sync", async ({ page }) => {
  await expect(page.getByRole("heading", { name: "Components", level: 1 })).toBeVisible();
  await expect(page.getByText(/installed files? differ from your config/)).toBeVisible();

  await page.getByRole("button", { name: "Preview install" }).first().click();
  await page.getByRole("button", { name: "Install", exact: true }).click();
  await expect(page.getByTestId("notice")).toContainText("Installed.");
  await expect(page.getByText(/^All \d+ installed files? match your config\.$/)).toBeVisible();
  await expect(page.getByText("In sync")).toBeVisible();
});

test.describe("approvals", () => {
  test.use({
    setup: {
      files: {
        "upstream/src-a/skills/gamma/SKILL.md": "---\nname: gamma\ndescription: gamma skill for tests\n---\n",
        "sources.yml":
          "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: https://example.com/a, ref: v1}\n",
        "dotcrate.lock":
          "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {sha: aaaa}\n",
        "install.yml": "runtimes:\n  claude:\n    skills: all\n",
      },
    },
  });

  test("the toolbar prompts for review before install, and clicking Review opens it", async ({ page }) => {
    await expect(page.getByText("1 vendored component waiting for review before install.")).toBeVisible();
    await page.getByRole("link", { name: "Review (1)" }).click();
    await expect(page.getByText("Needs review ×")).toBeVisible();
    await page.getByRole("button", { name: "Review", exact: true }).click();
    await expect(page.getByRole("dialog", { name: "Review" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Approve src-a/gamma" })).toBeVisible();
  });

  test("editing a source's git ref takes focus, and Escape or Cancel gives it back to Change", async ({ page }) => {
    await page.evaluate(() => (location.hash = "#sources"));
    const change = page.getByRole("button", { name: "Change", exact: true });
    const field = page.getByRole("textbox", { name: "git ref of src-a" });
    await change.click();
    await expect(field).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(field).toBeHidden();
    await expect(change).toBeFocused();
    await change.click();
    await page.getByRole("button", { name: "Cancel" }).click();
    await expect(change).toBeFocused();
  });
});

test("uninstall asks once more before it runs", async ({ page }) => {
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Uninstall…" }).click();
  await expect(page.getByText("Remove every file DotCrate installed? This cannot be cancelled.")).toBeVisible();
  const cancel = page.getByRole("group", { name: "Confirm uninstall" }).getByRole("button", { name: "Cancel" });
  await expect(cancel).toBeFocused();
  await cancel.click();
  await expect(page.getByText("Remove every file DotCrate installed?")).toHaveCount(0);

  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Uninstall…" }).click();
  await expect(cancel).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByText("Remove every file DotCrate installed?")).toHaveCount(0);
});

test("on a narrow screen Escape closes the file preview alone, then the inspector", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "alpha", exact: true }).click();
  const inspector = page.getByRole("dialog", { name: /^alpha:/ });
  await inspector.getByRole("button", { name: "Preview file" }).click();
  const preview = page.getByRole("dialog", { name: /^Preview:/ });
  await expect(preview).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(preview).toHaveCount(0);
  await expect(inspector).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(inspector).toHaveCount(0);
});

test("the files filter finds a path as the list shows it, from ~", async ({ page }) => {
  await page.evaluate(() => (location.hash = "#files"));
  await page.getByLabel("Filter by path").fill("~/.claude/skills/alpha");
  await expect(page.getByRole("row").filter({ hasText: "alpha" }).first()).toBeVisible();
  await expect(page.getByText("No files match this filter.")).toHaveCount(0);
});

test("a notice never moves the row just clicked", async ({ page }) => {
  await page.getByRole("button", { name: "Edit destinations" }).click();
  const box = page.getByRole("checkbox", { name: "alpha on claude" });
  const before = (await box.boundingBox())!.y;
  await box.click();
  await expect(page.getByTestId("notice")).toHaveCount(0);
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByTestId("notice")).toBeVisible();
  expect((await box.boundingBox())!.y).toBe(before);
});

test("closed inspector stays closed when the filter that hid the row is cleared", async ({ page }) => {
  await page.getByRole("button", { name: "alpha", exact: true }).click();
  const inspector = page.getByRole("dialog", { name: /^alpha:/ });
  await expect(inspector).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(inspector).toHaveCount(0);
  const filter = page.getByLabel("Search components");
  await filter.fill("beta");
  await filter.fill("");
  await expect(page.getByRole("button", { name: "alpha", exact: true })).toBeVisible();
  await expect(inspector).toHaveCount(0);
});

test.describe("an error in a component nothing selects", () => {
  test.use({
    setup: {
      files: {
        "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n",
        "skills/beta/SKILL.md": "---\nname: beta\ndescription: beta skill for tests\n---\n",
        "skills/beta/node_modules/x.js": "var x\n",
        "install.yml": "runtimes:\n  claude:\n    skills: [alpha]\n",
      },
    },
  });

  test("is listed in Files checks, marked not selected, and blocks no install", async ({ page }) => {
    await expect(page.getByRole("link", { name: "Fix errors" })).toHaveCount(0);
    await page.getByRole("link", { name: /^Files/ }).click();
    await expect(page.getByText("not selected", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Preview install" }).first().click();
    await page.getByRole("button", { name: "Install", exact: true }).first().click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");
  });
});

test.describe("a stale override for a removed component", () => {
  test.use({
    setup: {
      files: {
        "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n",
        "install.yml": "overrides:\n  own/deleted: renamed\nruntimes:\n  claude:\n    skills: all\n",
      },
    },
  });

  test("can be removed from Files Issues to repair the config", async ({ page, dotcrate }) => {
    await expect(page.getByRole("link", { name: "Fix errors" })).toBeVisible();
    await page.getByRole("link", { name: "Fix errors" }).click();
    await expect(page.getByRole("heading", { name: "Stale overrides" })).toBeVisible();
    await expect(page.getByRole("cell", { name: "own/deleted", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Remove", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Stale overrides" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Preview install", exact: true }).first()).toBeVisible();
    expect(dotcrate.read("install.yml")).not.toContain("own/deleted");
  });
});

test("installation refuses files changed since the preview", async ({ page, dotcrate }) => {
  await page.getByRole("button", { name: "Preview install" }).click();
  const dialog = page.getByRole("dialog", { name: "Preview install" });
  await expect(dialog).toContainText("alpha");
  dotcrate.write("skills/alpha/SKILL.md", dotcrate.read("skills/alpha/SKILL.md") + "\nChanged after preview\n");
  await dialog.getByRole("button", { name: "Install", exact: true }).click();
  await expect(page.getByTestId("notice")).toContainText("Install failed");
  await expect(page.getByTestId("report")).toContainText(/plan|preview/i);
});
