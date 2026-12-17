import { expect, test } from "./dotcrate";

test.use({
  setup: {
    files: {
      "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n\n" + "a line far wider than any drawer ".repeat(20) + "\n",
      "skills/beta/SKILL.md": "---\nname: beta\ndescription: beta skill for tests\n---\n",
      "install.yml": "runtimes:\n  claude:\n    skills: {all: true, exclude: [alpha]}\n  pi:\n    skills: {all: true, exclude: [alpha]}\n",
    },
  },
});

test("Select all selects the whole column, then turns off", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: "Edit destinations" }).click();
  const head = page.locator(".matrix th.rt", { hasText: "claude" });
  await expect(head.locator(".rt-sub").first()).toHaveText("1 of 2 selected");
  await head.getByRole("button", { name: "Select all" }).click();
  await expect(head.locator(".rt-sub").first()).toHaveText("2 of 2 selected");
  await expect(page.getByRole("checkbox", { name: "alpha on claude" })).toBeChecked();
  await expect(head.getByRole("button", { name: "Select all" })).toBeDisabled();
  await expect(page.getByTestId("notice")).toHaveCount(0);
});

test("a file preview wider than its drawer takes focus, so the keyboard can scroll it; a short one costs no Tab", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  for (const [name, wide] of [["alpha", true], ["beta", false]] as const) {
    await page.getByRole("button", { name, exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Preview file" }).click();
    const preview = page.getByRole("dialog", { name: /^Preview:/ });
    const close = preview.getByRole("button", { name: "Close" });
    await expect(close).toBeFocused();
    await page.keyboard.press("Tab");
    if (wide) await expect(preview.getByRole("region", { name: "Contents", exact: true })).toBeFocused();
    else await expect(close).toBeFocused();
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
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
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.getByRole("button", { name: "Edit destinations" }).click();
    const head = page.locator(".matrix th.rt", { hasText: "claude" });
    await expect(head.locator(".rt-sub").first()).toHaveText("0 of 2 selected");
    await head.getByRole("button", { name: "Select all" }).click();
    await expect(head.locator(".rt-sub").first()).toHaveText("2 of 2 selected");
  });
});
