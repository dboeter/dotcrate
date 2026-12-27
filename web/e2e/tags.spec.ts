import type { Page } from "@playwright/test";
import { expect, test } from "./dotcrate";
import { openDetails, row, rows, secondTab, twice } from "./steps";

// Tags on the Components screen (docs/architecture/gui.md, Tags): they
// find components and change nothing else.

const skill = (name: string) => `---\nname: ${name}\ndescription: ${name} for tests\n---\n`;
const files = {
  "skills/alpha/SKILL.md": skill("alpha"),
  "skills/beta/SKILL.md": skill("beta"),
  "skills/gamma/SKILL.md": skill("gamma"),
  "install.yml": "# kept\nruntimes:\n  claude:\n    skills: [alpha, beta]\n",
};

const names = (page: Page) => rows(page).locator("[data-name]");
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

    const details = await openDetails(page, "alpha");
    const save = details.getByRole("button", { name: "Save tags" });
    await expect(save).toBeDisabled();
    await details.getByRole("textbox", { name: "Tags" }).fill("Writing, drafts");
    await save.click();
    await expect(details.getByRole("textbox", { name: "Tags" })).toHaveValue("drafts, writing");
    await expect(save).toBeDisabled();
    await expect(row(page, "skills/own/alpha").locator(".tag")).toHaveText(["drafts", "writing"]);
    expect(dotcrate.read("tags.yml")).toContain("skills/own/alpha: [drafts, writing]");
    expect(dotcrate.read("install.yml")).toBe(before);

    // a tag in use is one click for the next component
    const next = await openDetails(page, "beta");
    await next.getByRole("button", { name: "writing", exact: true }).click();
    await next.getByRole("button", { name: "Save tags" }).click();
    await expect(next.getByRole("button", { name: "Save tags" })).toBeDisabled();
    await expect(next.getByRole("textbox", { name: "Tags" })).toBeFocused();

    await filter(page).selectOption({ label: "writing (2)" });
    await expect(names(page)).toHaveText(["alpha", "beta"]);
    await filter(page).selectOption({ label: "No tags (1)" });
    await expect(names(page)).toHaveText(["gamma"]);

    // a search that the tag filter narrows says so, and can undo it
    await page.getByRole("searchbox", { name: "Search components" }).fill("for tests");
    await expect(page.getByTestId("search-status")).toContainText("2 more matches are hidden by the filters.");
    await page.getByRole("button", { name: "Show all matches" }).click();
    await expect(filter(page)).toHaveValue("");
    await expect(rows(page)).toHaveCount(3);
  });
});

test.describe("with an entry whose component is gone", () => {
  test.use({ setup: { files: { ...files, "tags.yml": "# mine\ntags:\n  skills/own/alpha: [x]\n  skills/own/old: [y]\n  skills/own/older: [z]\n" } } });

  test("the entries are listed and can be removed one by one", async ({ page, dotcrate }) => {
    const before = await decided(page, "/api/refresh", () => page.getByRole("button", { name: "Refresh" }).click());
    await page.getByText("2 tagged components are gone or renamed").click();
    const remove = (name: string) => page.getByRole("button", { name: `Remove the tags of skills/own/${name}`, exact: true });
    // the next one moves up under the pointer, and a double click leaves it alone
    await twice(page, remove("old"));
    await page.waitForTimeout(300);
    await expect(remove("old")).toHaveCount(0);
    await expect(page.getByText("1 tagged component is gone or renamed")).toBeVisible();
    expect(await decided(page, "/api/tags", () => remove("older").click())).toBe(before);
    await expect(page.getByText(/gone or renamed/)).toHaveCount(0);
    await expect(page.locator("main")).toBeFocused();
    expect(dotcrate.read("tags.yml")).toBe("# mine\ntags:\n  skills/own/alpha: [x]\n");
  });
});

test.describe("with a tags.yml that cannot be read", () => {
  test.use({ setup: { files: { ...files, "tags.yml": "tags: [" } } });

  test("the library and the install stay available", async ({ page, dotcrate }) => {
    await expect(page.getByText("Tags are not shown, because tags.yml cannot be read")).toBeVisible();
    await expect(rows(page)).toHaveCount(3);
    await expect(filter(page)).toHaveCount(0);
    const details = await openDetails(page, "alpha");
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
    const details = await openDetails(page, "alpha");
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

  test("a save in another tab is not overwritten", async ({ page, dotcrate }) => {
    const { field, save, details } = await open(page);
    await field.fill("x, mine");
    const other = await secondTab(page);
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
