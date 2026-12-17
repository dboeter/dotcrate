import type { Page } from "@playwright/test";
import { expect, test } from "./dotcrate";

// Tags on the Components screen (docs/architecture/gui.md, Tags): they
// find components and change nothing else.

const skill = (name: string) => `---\nname: ${name}\ndescription: ${name} for tests\n---\n`;
const files = {
  "skills/alpha/SKILL.md": skill("alpha"),
  "skills/beta/SKILL.md": skill("beta"),
  "skills/gamma/SKILL.md": skill("gamma"),
  "install.yml": "# kept\nruntimes:\n  claude:\n    skills: [alpha, beta]\n",
};

const rows = (page: Page) => page.locator("ul.library > li");
const names = (page: Page) => rows(page).locator(".identity .name");
const filter = (page: Page) => page.getByRole("combobox", { name: "Tag", exact: true });
/** The plan and the components without their tags, from the answer that act causes. */
async function decided(page: Page, path: string, act: () => Promise<void>): Promise<string> {
  const [answer] = await Promise.all([page.waitForResponse((r) => r.url().endsWith(path)), act()]);
  const { state } = (await answer.json()) as { state: { planDigest: string; components: object[] } };
  expect(state.planDigest).not.toBe("");
  return JSON.stringify([state.planDigest, state.components.map((c) => ({ ...c, tags: [] }))]);
}

test.describe("without tags", () => {
  test.use({ setup: { files } });

  test("a first tag is saved, filters the list and changes no selection", async ({ page, dotcrate }) => {
    await expect(rows(page)).toHaveCount(3);
    await expect(filter(page)).toHaveCount(0);
    const before = dotcrate.read("install.yml");

    await page.getByRole("button", { name: "alpha", exact: true }).click();
    const details = page.getByRole("dialog", { name: "alpha" });
    const save = details.getByRole("button", { name: "Save tags" });
    await expect(save).toBeDisabled();
    await details.getByRole("textbox", { name: "Tags" }).fill("Writing, drafts");
    await save.click();
    await expect(details.getByRole("textbox", { name: "Tags" })).toHaveValue("drafts, writing");
    await expect(save).toBeDisabled();
    await page.keyboard.press("Escape");
    await expect(rows(page).first()).toContainText("Tags: drafts, writing");
    expect(dotcrate.read("tags.yml")).toContain("skills/own/alpha: [drafts, writing]");
    expect(dotcrate.read("install.yml")).toBe(before);

    // a tag in use is one click for the next component
    await page.getByRole("button", { name: "beta", exact: true }).click();
    const next = page.getByRole("dialog", { name: "beta" });
    await next.getByRole("button", { name: "writing", exact: true }).click();
    await next.getByRole("button", { name: "Save tags" }).click();
    await expect(next.getByRole("button", { name: "Save tags" })).toBeDisabled();
    await page.keyboard.press("Escape");

    await filter(page).selectOption({ label: "writing (2)" });
    await expect(names(page)).toHaveText(["alpha", "beta"]);
    await filter(page).selectOption({ label: "No tags (1)" });
    await expect(names(page)).toHaveText(["gamma"]);

    // a search that the tag filter narrows says so, and can undo it
    await page.getByRole("searchbox", { name: "Search components" }).fill("for tests");
    await expect(page.locator(".search-status")).toContainText("2 more matches are hidden by the filters.");
    await page.getByRole("button", { name: "Show all matches" }).click();
    await expect(filter(page)).toHaveValue("");
    await expect(rows(page)).toHaveCount(3);
  });
});

test.describe("with an entry whose component is gone", () => {
  test.use({ setup: { files: { ...files, "tags.yml": "# mine\ntags:\n  skills/own/alpha: [x]\n  skills/own/old: [y]\n" } } });

  test("the entry is listed and can be removed", async ({ page, dotcrate }) => {
    const before = await decided(page, "/api/refresh", () => page.getByRole("button", { name: "Refresh" }).click());
    const note = page.getByText("1 tagged component is gone or renamed");
    await note.click();
    const remove = page.getByRole("button", { name: "Remove the tags of skills/own/old" });
    expect(await decided(page, "/api/tags", () => remove.click())).toBe(before);
    await expect(note).toHaveCount(0);
    expect(dotcrate.read("tags.yml")).toBe("# mine\ntags:\n  skills/own/alpha: [x]\n");
  });
});

test.describe("with a tags.yml that cannot be read", () => {
  test.use({ setup: { files: { ...files, "tags.yml": "tags: [" } } });

  test("the library and the install stay available", async ({ page, dotcrate }) => {
    await expect(page.getByText("Tags are not shown, because tags.yml cannot be read")).toBeVisible();
    await expect(rows(page)).toHaveCount(3);
    await expect(filter(page)).toHaveCount(0);
    await page.getByRole("button", { name: "alpha", exact: true }).click();
    const details = page.getByRole("dialog", { name: "alpha" });
    await details.getByRole("textbox", { name: "Tags" }).fill("x");
    await details.getByRole("button", { name: "Save tags" }).click();
    await expect(page.getByText(/correct the file first/).first()).toBeVisible();
    expect(dotcrate.read("tags.yml")).toBe("tags: [");
  });
});

test.describe("with tags that change elsewhere", () => {
  const long = "w".repeat(40);
  test.use({ setup: { files: { ...files, "tags.yml": `tags:\n  skills/own/alpha: [x]\n  skills/own/beta: [${long}]\n` } } });

  const open = async (page: Page) => {
    await page.getByRole("button", { name: "alpha", exact: true }).click();
    const details = page.getByRole("dialog", { name: "alpha" });
    return { field: details.getByRole("textbox", { name: "Tags" }), save: details.getByRole("button", { name: "Save tags" }), details };
  };

  test("an edit of the file is not overwritten, also by a second click", async ({ page, dotcrate }) => {
    const { field, save, details } = await open(page);
    await field.fill("x, y");
    const outside = "tags:\n  skills/own/alpha: [x, by-hand]\n";
    dotcrate.write("tags.yml", outside);
    await save.click();
    await expect(page.getByText(/changed in tags.yml since they were shown/)).toBeVisible();
    await expect(field).toHaveValue("by-hand, x");
    await expect(details).toContainText("You typed: x, y");
    await expect(save).toBeDisabled();
    expect(dotcrate.read("tags.yml")).toBe(outside);

    await field.fill("by-hand, x, y");
    await save.click();
    await expect(save).toBeDisabled();
    await expect(details).not.toContainText("You typed");
    expect(dotcrate.read("tags.yml")).toContain("skills/own/alpha: [by-hand, x, y]");
  });

  test("a save in another tab is not overwritten", async ({ page, dotcrate, context }) => {
    const { field, save, details } = await open(page);
    await field.fill("x, mine");
    const other = await context.newPage();
    const key = await page.evaluate(() => JSON.stringify(Object.entries(sessionStorage)));
    await other.addInitScript((entries) => {
      for (const [k, v] of JSON.parse(entries) as [string, string][]) sessionStorage.setItem(k, v);
    }, key);
    await other.goto(page.url());
    const there = await open(other);
    await there.field.fill("x, theirs");
    await there.save.click();
    await expect(there.save).toBeDisabled();

    await save.click();
    await expect(field).toHaveValue("theirs, x");
    await expect(details).toContainText("You typed: mine, x");
    await expect(save).toBeDisabled();
    expect(dotcrate.read("tags.yml")).toContain("skills/own/alpha: [theirs, x]");
  });

  test("a long tag does not make a narrow page scroll sideways", async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 700 });
    await expect(filter(page)).toBeVisible();
    await filter(page).selectOption(long);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320);
    const box = await filter(page).boundingBox();
    expect(box && box.x + box.width).toBeLessThanOrEqual(320);
  });
});
