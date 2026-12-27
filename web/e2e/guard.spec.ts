import { expect, test } from "./dotcrate";
import { dock, go, notice, openDetails, openSource, row, slot, twice } from "./steps";

// Accessibility and focus invariants across drawers, notices, and the list.

test("with a drawer open, Tab reaches the notice's Dismiss", async ({ page }) => {
  const drawer = await openSource(page, "alpha");
  await drawer.getByRole("button", { name: "Close" }).click();
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(notice(page)).toBeVisible();
  await page.getByRole("button", { name: "Source", exact: true }).first().click();
  await expect(drawer.getByRole("button", { name: "Close" })).toBeFocused();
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
  const yes = page.getByRole("group", { name: "Confirm uninstall" }).getByRole("button", { name: "Uninstall" });
  const rest = await yes.evaluate((el) => getComputedStyle(el).backgroundColor);
  await yes.hover();
  await page.waitForTimeout(300);
  expect(await yes.evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(rest);
});

test("no window is too narrow for a slot: nothing scrolls sideways, also with a column for every runtime", async ({ page }) => {
  await page.getByRole("button", { name: "5 more runtimes" }).click();
  for (const width of [1100, 1024, 760, 390, 320]) {
    await page.setViewportSize({ width, height: 900 });
    for (const runtime of ["claude", "codex", "pi"]) {
      const box = slot(page, "alpha", runtime);
      await expect(box, `${runtime} at ${width} px`).toBeInViewport({ ratio: 1 });
      // its label is what a finger has to hit
      const size = (await page.locator("label").filter({ has: box }).boundingBox())!;
      expect(Math.min(size.width, size.height), `${runtime} at ${width} px`).toBeGreaterThanOrEqual(24);
    }
    const wide = await page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollWidth > e.clientWidth + 1 && /auto|scroll/.test(getComputedStyle(e).overflowX)).length);
    expect(wide, `boxes that scroll sideways at ${width} px`).toBe(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth), `the page at ${width} px`).toBeLessThanOrEqual(width);
  }
});

test("on a phone the runtimes that nothing uses can be shown and put away too", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(slot(page, "alpha", "pi")).toHaveCount(0);
  await page.getByRole("button", { name: "5 more runtimes" }).click();
  await expect(slot(page, "alpha", "pi")).toBeVisible();
  await page.getByRole("button", { name: "Fewer runtimes" }).click();
  await expect(slot(page, "alpha", "pi")).toHaveCount(0);
});

test("a double click on a name opens its details, and a click beside them closes them", async ({ page }) => {
  // the details cover the list here, and leave the name under what lies behind them
  await page.setViewportSize({ width: 1000, height: 844 });
  await twice(page, page.getByRole("button", { name: "alpha", exact: true }));
  await page.waitForTimeout(300);
  await expect(page.getByTestId("details")).toHaveRole("dialog");
  await page.mouse.click(200, 700);
  await expect(page.getByTestId("details")).toHaveCount(0);
});

test("an open drawer holds the page behind it still", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 400 });
  await openSource(page, "alpha");
  const y = await page.evaluate(() => window.scrollY);
  await page.keyboard.press("PageDown");
  await page.keyboard.press("PageDown");
  await page.waitForTimeout(300);
  expect(await page.evaluate(() => window.scrollY)).toBe(y);
});

test("the skip link moves focus to the content without scrolling the title away", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 400 });
  await go(page, "Install");
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.getByRole("button", { name: "Skip to content" }).focus();
  await page.keyboard.press("Enter");
  await expect.poll(() => page.evaluate(() => document.activeElement?.className ?? "")).toContain("content");
  expect(await page.evaluate(() => window.scrollY)).toBe(0);
});

test("the name field gives a component its own name back, and focus stays in the details", async ({ page }) => {
  const details = await openDetails(page, "alpha");
  const name = details.getByLabel("Installed name");
  await name.fill("renamed");
  await details.getByRole("button", { name: "Rename" }).click();
  const was = row(page, "skills/own/alpha").getByText("ships as alpha");
  await expect(was).toBeVisible();
  await expect(notice(page)).toHaveCount(0);
  await name.fill("");
  await details.getByRole("button", { name: "Use its own name" }).click();
  await expect(was).toHaveCount(0);
  await expect(details.getByRole("button", { name: "Rename" })).toBeDisabled();
  await page.waitForTimeout(100); // the focus is put back after the next frame
  expect(await details.evaluate((el) => el.contains(document.activeElement))).toBe(true);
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
  // a click on the edge of the menu takes the focus off its actions, and ArrowUp then starts at the last one
  const menu = page.getByRole("menu", { name: "More actions" });
  await menu.click({ position: { x: 2, y: 2 } });
  await expect(menu).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(uninstall).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(check).toHaveCount(0);
  await expect(trigger).toBeFocused();
});

test("the component types are tabs that the arrow keys move between", async ({ page }) => {
  const all = page.getByRole("tab", { name: /^All/ });
  const skills = page.getByRole("tab", { name: /^Skills/ });
  await all.focus();
  await page.keyboard.press("ArrowRight");
  await expect(skills).toBeFocused();
  await expect(skills).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tabpanel", { name: /^Skills/ })).toBeVisible();
});

test("the dark colour scheme turns the floor and the boards dark blue", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark" });
  const floor = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  const board = await page.locator("tbody td").first().evaluate((el) => getComputedStyle(el).backgroundColor);
  expect(floor).toBe("rgb(7, 20, 34)");
  expect(board).toBe("rgb(14, 33, 54)");
});

test("a notice that stays covers nothing that cannot be scrolled out from under it", async ({ page, dotcrate }) => {
  await page.setViewportSize({ width: 390, height: 440 });
  dotcrate.write("install.yml", "runtimes: {}\n");
  await slot(page, "beta", "claude").click();
  const alert = page.getByRole("alert");
  await expect(alert).toContainText("Manifest changed on disk");
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  const [last, over] = await Promise.all([slot(page, "beta", "claude").boundingBox(), alert.boundingBox()]);
  expect(last!.y + last!.height).toBeLessThanOrEqual(over!.y);
});

test("the next step stands at the foot of every screen", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  for (const at of ["components", "sources", "runtimes", "install", "install/checks", "install/files", "add"]) {
    await page.evaluate((h) => (location.hash = `#${h}`), at);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    const box = (await dock(page).boundingBox())!;
    expect(box.y + box.height, at).toBe(720);
  }
});
