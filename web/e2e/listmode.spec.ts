import { expect, test } from "./dotcrate";
import { notice, openSource, rule, slot } from "./steps";

test.use({
  setup: {
    files: {
      "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n" + "a line of a file longer than any drawer\n".repeat(120),
      "skills/beta/SKILL.md": "---\nname: beta\ndescription: beta skill for tests\n---\n",
      "install.yml": "runtimes:\n  claude:\n    skills: {all: true, exclude: [alpha]}\n  pi:\n    skills: {all: true, exclude: [alpha]}\n",
    },
  },
});

test("Select all selects the whole column, then turns off, and Undo puts the list back", async ({ page, dotcrate }) => {
  const head = rule(page, "Skills", "claude");
  const all = page.getByRole("menuitem", { name: "Select all skills" });
  await expect(head).toHaveAccessibleName("Skills on claude: all but 1");
  await head.click();
  await all.click();
  await expect(head).toHaveAccessibleName("Skills on claude: all");
  await expect(slot(page, "alpha", "claude")).toBeChecked();
  await expect(rule(page, "Skills", "pi")).toHaveAccessibleName("Skills on pi: all but 1");
  await head.click();
  await expect(all).toBeDisabled();
  await page.keyboard.press("Escape");

  await expect(notice(page)).toHaveText("claude now takes all skills, new ones too.");
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(head).toHaveAccessibleName("Skills on claude: all but 1");
  await expect(slot(page, "alpha", "claude")).not.toBeChecked();
  expect(dotcrate.read("install.yml")).toMatch(/claude:[\s\S]*exclude: \[alpha\][\s\S]*pi:/);
});

test("Select none empties the column, and Undo puts the list back", async ({ page, dotcrate }) => {
  const head = rule(page, "Skills", "pi");
  await head.click();
  await page.getByRole("menuitem", { name: "Select none" }).click();
  await expect(head).toHaveAccessibleName("Skills on pi: none");
  await expect(slot(page, "beta", "pi")).not.toBeChecked();
  await expect.poll(() => dotcrate.read("install.yml")).toMatch(/pi:\s+skills: \[\]/);
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(head).toHaveAccessibleName("Skills on pi: all but 1");
  await expect(slot(page, "beta", "pi")).toBeChecked();
});

test("a file longer than its drawer takes focus, so the keyboard can scroll it; a short one costs no Tab", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await slot(page, "alpha", "claude").check();
  for (const [name, long] of [["alpha", true], ["beta", false]] as const) {
    const drawer = await openSource(page, name);
    await page.keyboard.press("Tab");
    if (long) await expect(drawer.getByRole("region", { name: "Contents", exact: true })).toBeFocused();
    else await expect(drawer.getByRole("button", { name: "Close" })).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(drawer).toHaveCount(0);
  }
});

test.describe("an empty list", () => {
  test.use({
    setup: {
      files: {
        "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n",
        "skills/beta/SKILL.md": "---\nname: beta\ndescription: beta skill for tests\n---\n",
        "install.yml": "runtimes:\n  claude:\n    skills: []\n",
      },
    },
  });

  test("Select all selects every component", async ({ page }) => {
    const head = rule(page, "Skills", "claude");
    await expect(head).toHaveAccessibleName("Skills on claude: none");
    await head.click();
    await page.getByRole("menuitem", { name: "Select all skills" }).click();
    await expect(head).toHaveAccessibleName("Skills on claude: all");
    for (const name of ["alpha", "beta"]) await expect(slot(page, name, "claude")).toBeChecked();
  });
});
