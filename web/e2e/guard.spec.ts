import { expect, test } from "./dotcrate";

// Accessibility and focus invariants across drawers, notices, and tables.

test("with a drawer open, Tab reaches the notice's Dismiss", async ({ page }) => {
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByTestId("notice")).toBeVisible();
  await page.locator("nav.nav a", { hasText: "Files" }).click();
  await page.getByRole("button", { name: "Diff" }).first().click();
  await expect(page.getByRole("dialog").getByRole("button", { name: "Close" })).toBeFocused();
  const dismiss = page.getByRole("button", { name: "Dismiss" });
  let reached = false;
  for (let i = 0; i < 12 && !reached; i++) {
    await page.keyboard.press("Tab");
    reached = await dismiss.evaluate((el) => el === document.activeElement);
  }
  expect(reached).toBe(true);
});

test("the uninstall confirm button stays red under the pointer", async ({ page }) => {
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Uninstall…" }).click();
  const go = page.getByRole("group", { name: "Confirm uninstall" }).getByRole("button", { name: "Uninstall" });
  const rest = await go.evaluate((el) => getComputedStyle(el).backgroundColor);
  await go.hover();
  await page.waitForTimeout(300);
  expect(await go.evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(rest);
});

test("the component name stays in view while the matrix scrolls sideways", async ({ page }) => {
  await page.setViewportSize({ width: 760, height: 900 });
  await page.getByRole("button", { name: "Edit destinations" }).click();
  const box = page.locator(".scroll:has(table.matrix)");
  await box.evaluate((el) => (el.scrollLeft = el.scrollWidth));
  const name = page.locator("table.matrix tbody td.name-col").first();
  const [b, n] = await Promise.all([box.boundingBox(), name.boundingBox()]);
  expect(n!.x).toBeGreaterThanOrEqual(b!.x - 1);
});

test("an open drawer holds the page behind it still", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 500 });
  await page.locator("nav.nav a", { hasText: "Files" }).click();
  await page.getByRole("button", { name: "Diff" }).first().click();
  await expect(page.getByRole("dialog").getByRole("button", { name: "Close" })).toBeFocused();
  const y = await page.evaluate(() => window.scrollY);
  await page.keyboard.press("PageDown");
  await page.keyboard.press("PageDown");
  await page.waitForTimeout(300);
  expect(await page.evaluate(() => window.scrollY)).toBe(y);
});

test("Tab into the next row never leaves its checkbox under the pinned name", async ({ page }) => {
  await page.setViewportSize({ width: 760, height: 900 });
  await page.getByRole("button", { name: "Edit destinations" }).click();
  const rows = page.locator("table.matrix tbody tr");
  await rows.nth(0).locator("input[type=checkbox]").last().focus();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Tab");
  await page.waitForTimeout(150);
  const edge = await page.locator("table.matrix thead th.name-col").evaluate((el) => el.getBoundingClientRect().right);
  const left = await page.evaluate(() => (document.activeElement as HTMLElement).getBoundingClientRect().left);
  expect(await page.evaluate(() => (document.activeElement as HTMLInputElement).type)).toBe("checkbox");
  expect(left).toBeGreaterThanOrEqual(edge);
});

test("the skip link moves focus to the content without scrolling the title away", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 400 });
  await page.locator("nav.nav a", { hasText: "Files" }).click();
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.getByRole("button", { name: "Skip to content" }).focus();
  await page.keyboard.press("Enter");
  await expect.poll(() => page.evaluate(() => document.activeElement?.className ?? "")).toContain("content");
  expect(await page.evaluate(() => window.scrollY)).toBe(0);
});

test("Set says Reset when removing an override, and focus stays in the inspector", async ({ page }) => {
  await page.getByRole("button", { name: "Edit destinations" }).click();
  await page.locator("table.matrix tbody button.name").first().click();
  const inspector = page.getByRole("dialog");
  const name = inspector.getByLabel("Installed name");
  await name.fill("renamed");
  await inspector.getByRole("button", { name: "Set", exact: true }).click();
  const sub = page.locator("table.matrix .sub", { hasText: "originally" });
  await expect(sub).toHaveCount(1);
  await expect(page.getByTestId("notice")).toHaveCount(0);
  await name.fill("");
  const reset = inspector.getByRole("button", { name: "Reset", exact: true });
  await reset.click();
  await expect(sub).toHaveCount(0);
  await expect(inspector.getByRole("button", { name: "Set", exact: true })).toBeDisabled();
  await expect.poll(() => inspector.evaluate((el) => el.contains(document.activeElement))).toBe(true);
});

test("More actions menu supports arrow keys and returns focus on Escape", async ({ page }) => {
  const trigger = page.getByRole("button", { name: "More actions" });
  await trigger.click();
  const check = page.getByRole("menuitem", { name: "Run checks" });
  const uninstall = page.getByRole("menuitem", { name: "Uninstall…" });
  await expect(check).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(uninstall).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(check).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(check).toHaveCount(0);
  await expect(trigger).toBeFocused();
});

test("Files tabs support keyboard arrow navigation and expose a tabpanel", async ({ page }) => {
  await page.locator("nav.nav a", { hasText: "Files" }).click();
  const issues = page.getByRole("tab", { name: /^Issues/ });
  const installed = page.getByRole("tab", { name: /^Installed/ });
  await issues.focus();
  await page.keyboard.press("ArrowRight");
  await expect(installed).toBeFocused();
  await expect(installed).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tabpanel")).toBeVisible();
});

test("dark color scheme switches the canvas and grouped surfaces to dark macOS tones", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark" });
  const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  const card = await page.locator(".group-card").first().evaluate((el) => getComputedStyle(el).backgroundColor);
  expect(bg).toBe("rgb(28, 28, 30)");
  expect(card).toBe("rgb(44, 44, 46)");
});
