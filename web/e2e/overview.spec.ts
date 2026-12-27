import { appendFileSync, chmodSync, existsSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "./dotcrate";
import { change, dock, go, install, installShown, notice, openDetails, slot, twice, waits } from "./steps";

test("opens on Components, says what the next install does, and install brings files in sync", async ({ page }) => {
  await expect(page.getByRole("heading", { name: "Components", level: 1 })).toBeVisible();
  await expect(dock(page)).toContainText("The next install adds 2 components.");

  await install(page);
  await expect(page.getByText(/^All \d+ installed files? match your config\./)).toBeVisible();
  await expect(dock(page)).toContainText("Everything matches your config.");
  await expect(waits(page, "Install")).toHaveCount(0);
});

test("a double click on Preview install shows the plan, and does not install it", async ({ page, dotcrate }) => {
  await twice(page, dock(page).getByRole("link", { name: "Preview install" }));
  await expect(page.getByRole("heading", { level: 1, name: "Install" })).toBeVisible();
  await expect(dock(page).getByRole("button", { name: "Install", exact: true })).toBeEnabled();
  expect(existsSync(join(dotcrate.home, ".claude/skills"))).toBe(false);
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

  test("the next step is the review before it is the install, and it opens the review", async ({ page }) => {
    await expect(dock(page)).toContainText("1 borrowed component needs your review before anything installs.");
    // the install says the same, and offers no install
    await go(page, "Install");
    await expect(change(page, "claude", "gamma").getByRole("link", { name: "Needs your review first" })).toBeVisible();
    await expect(dock(page).getByRole("button", { name: "Install", exact: true })).toHaveCount(0);
    await dock(page).getByRole("link", { name: "Review 1" }).click();
    await expect(page.getByTestId("review")).toContainText("src-a/gamma");
    await expect(dock(page).getByRole("button", { name: "Approve src-a/gamma" })).toBeVisible();
  });

  test("editing a source's git ref takes focus, and Escape or Cancel gives it back to Change", async ({ page }) => {
    await go(page, "Sources");
    const ref = page.getByRole("button", { name: "Change", exact: true });
    const field = page.getByRole("textbox", { name: "git ref of src-a" });
    await ref.click();
    await expect(field).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(field).toBeHidden();
    await expect(ref).toBeFocused();
    await ref.click();
    await page.getByRole("button", { name: "Cancel" }).click();
    await expect(ref).toBeFocused();
  });
});

test.describe("a config that selects nothing yet", () => {
  test.use({ setup: { files: { "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha for tests\n---\n", "install.yml": "runtimes:\n  claude:\n    skills: []\n" } } });

  test("every screen leads to the list of components, and there the next step says what to do", async ({ page }) => {
    const choose = dock(page).getByText("Nothing is selected yet. Tick the runtimes that a component should go to.");
    await expect(choose).toBeVisible();
    await expect(dock(page).getByRole("link")).toHaveCount(0);
    for (const at of ["Sources", "Runtimes", "Install"] as const) {
      await go(page, at);
      await dock(page).getByRole("link", { name: "Choose components" }).click();
      await expect(choose).toBeVisible();
    }
    await slot(page, "alpha", "claude").check();
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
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

test("on a narrow screen Escape closes the comparison alone, then the details", async ({ page, dotcrate }) => {
  dotcrate.cli("install");
  appendFileSync(join(dotcrate.home, ".claude/skills/alpha/SKILL.md"), "edited in place\n");
  await page.getByRole("button", { name: "Refresh" }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  const details = await openDetails(page, "alpha");
  await expect(details).toHaveRole("dialog");
  await details.getByRole("button", { name: "SKILL.md" }).click();
  const drawer = page.getByRole("dialog", { name: /^What the next install changes/ });
  await expect(drawer).toContainText("edited in place");
  await page.keyboard.press("Escape");
  await expect(drawer).toHaveCount(0);
  await expect(details).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(details).toHaveCount(0);
  await expect(page.getByRole("button", { name: "alpha", exact: true })).toBeFocused();
});

test("the files filter finds a path as the list shows it, from ~, at the address an old bookmark holds", async ({ page }) => {
  await page.evaluate(() => (location.hash = "#files"));
  await page.getByLabel("Filter the files").fill("~/.claude/skills/alpha");
  await expect(page.getByTestId("file-row")).toHaveCount(1);
  await expect(page.getByTestId("file-row")).toContainText("SKILL.md");
  await page.getByLabel("Filter the files").fill("no such path");
  await expect(page.getByText("No files match this filter.")).toBeVisible();
});

test("a fold the reader opened stays open when the config is read again", async ({ page }) => {
  await page.evaluate(() => (location.hash = "#install/files"));
  await page.locator("summary", { hasText: "alpha" }).click();
  const file = page.getByTestId("file-row").filter({ hasText: "SKILL.md" }).first();
  await expect(file).toBeVisible();
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(notice(page)).toContainText("Reloaded the config.");
  await expect(file).toBeVisible();
});

test("a notice never moves the row just clicked", async ({ page }) => {
  const box = slot(page, "alpha", "claude");
  const before = (await box.boundingBox())!.y;
  await box.click();
  await expect(notice(page)).toHaveCount(0);
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(notice(page)).toBeVisible();
  expect((await box.boundingBox())!.y).toBe(before);
});

test("closed details stay closed when the filter that hid the row is cleared", async ({ page }) => {
  const details = await openDetails(page, "alpha");
  await details.getByRole("button", { name: "Close details" }).click();
  await expect(details).toHaveCount(0);
  const filter = page.getByLabel("Search components");
  await filter.fill("beta");
  await expect(page.getByRole("button", { name: "alpha", exact: true })).toHaveCount(0);
  await filter.fill("");
  await expect(page.getByRole("button", { name: "alpha", exact: true })).toBeVisible();
  await expect(details).toHaveCount(0);
});

test("details whose row a search took away give the focus to the screen when they close", async ({ page }) => {
  const details = await openDetails(page, "alpha");
  await page.getByLabel("Search components").fill("beta");
  await expect(page.getByRole("button", { name: "alpha", exact: true })).toHaveCount(0);
  await details.getByRole("button", { name: "Close details" }).click();
  await expect(details).toHaveCount(0);
  await expect(page.locator("main")).toBeFocused();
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

  test("is listed in the checks, marked not selected, and blocks no install", async ({ page }) => {
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
    await go(page, "Install");
    await page.getByRole("link", { name: /^Checks/ }).click();
    await expect(page.getByTestId("findings")).toContainText("not selected on any runtime, so it does not block install");
    await expect(page.getByText("Nothing in this list blocks an install.")).toBeVisible();
    await page.getByRole("link", { name: /^Changes/ }).click();
    await installShown(page);
  });
});

test.describe("an error in a component a runtime selects", () => {
  test.use({
    setup: {
      files: {
        "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n",
        "skills/alpha/node_modules/x.js": "var x\n",
        "install.yml": "runtimes:\n  claude:\n    skills: all\n",
      },
    },
  });

  test("shows in its details and leads to the checks", async ({ page }) => {
    await expect(dock(page)).toContainText("1 error in your config blocks install.");
    const details = await openDetails(page, "alpha");
    const errors = details.getByTestId("errors");
    await expect(errors).toContainText("This error blocks install:");
    await expect(errors).toContainText("node_modules");
    await errors.getByRole("link", { name: "See all checks" }).click();
    await expect(page.getByTestId("findings")).toContainText("node_modules");
  });
});

test.describe("a stale override for a removed component", () => {
  test.use({
    setup: {
      files: {
        "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n",
        "install.yml": "overrides:\n  own/deleted: renamed\n  own/older: kept\nruntimes:\n  claude:\n    skills: all\n",
      },
    },
  });

  test("can be removed from the checks to repair the config", async ({ page, dotcrate }) => {
    await dock(page).getByRole("link", { name: "See the errors" }).click();
    const gone = page.getByRole("heading", { name: "Names for components that are gone" });
    await expect(gone).toBeVisible();
    await expect(page.locator("main")).toContainText("own/deleted installs as renamed");
    // the next one moves up under the pointer, and a double click leaves it alone
    const remove = page.getByRole("button", { name: "Remove", exact: true });
    await twice(page, remove.first());
    await page.waitForTimeout(300);
    await expect(page.locator("main")).not.toContainText("own/deleted");
    await expect(page.locator("main")).toContainText("own/older installs as kept");
    await remove.click();
    await expect(gone).toHaveCount(0);
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
    expect(dotcrate.read("install.yml")).not.toContain("own/");
  });
});

test("installation refuses files changed since the preview", async ({ page, dotcrate }) => {
  await go(page, "Install");
  await expect(change(page, "claude", "alpha")).toBeVisible();
  dotcrate.write("skills/alpha/SKILL.md", dotcrate.read("skills/alpha/SKILL.md") + "\nChanged after preview\n");
  await dock(page).getByRole("button", { name: "Install", exact: true }).click();
  await expect(notice(page)).toContainText("Nothing was installed, because the plan changed after you opened it.");
  await expect(dock(page)).toContainText("The plan changed after you opened it.");
  expect(existsSync(join(dotcrate.home, ".claude/skills"))).toBe(false);
});

test("an install that cannot write says so, and the page still knows what is left to do", async ({ page, dotcrate }) => {
  const runtime = join(dotcrate.home, ".claude");
  chmodSync(runtime, 0o555);
  await go(page, "Install");
  await dock(page).getByRole("button", { name: "Install", exact: true }).click();
  await expect(notice(page)).toContainText(/^Install failed: .*permission denied/);
  chmodSync(runtime, 0o755);
  if (await page.getByTestId("report").count()) await page.keyboard.press("Escape");
  await expect(change(page, "claude", "alpha")).toBeVisible();
  await installShown(page);
  await expect(page.getByRole("heading", { name: "Nothing to install" })).toBeVisible();
});
