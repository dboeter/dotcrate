import { expect, test } from "./dotcrate";
import { install, notice, rule, slot } from "./steps";

test("toggle a component saves immediately and installs cleanly", async ({ page, dotcrate }) => {
  const box = slot(page, "alpha", "claude");
  await expect(box).toBeChecked();
  await box.uncheck();
  await expect(box).not.toBeChecked();

  // The manifest on disk updates without a save step, keeping comments
  // intact. The checkbox turns before the save ends, so wait for the file.
  await expect.poll(() => dotcrate.read("install.yml")).toMatch(/exclude:[\s\S]*alpha/);
  expect(dotcrate.read("install.yml")).toContain("# header kept");

  // Install is the one explicit apply step.
  await install(page);
  await page.getByRole("button", { name: "View report" }).click();
  await expect(page.getByTestId("report")).toContainText("Install done");
});

test("unchecking the last selected component on an all-list works cleanly, and Select all stays available after re-ticking", async ({ page, dotcrate }) => {
  const a = slot(page, "alpha", "claude");
  const b = slot(page, "beta", "claude");
  // Click both in sequence without waiting for the first save to settle.
  await a.click();
  await b.click();
  await expect(a).not.toBeChecked();
  await expect(b).not.toBeChecked();
  await expect(notice(page)).toHaveCount(0);
  await expect.poll(() => dotcrate.read("install.yml")).toContain("skills: []");

  // Re-ticking both leaves a literal list, so Select all stays available to return to all: true.
  await a.check();
  await b.check();
  const head = rule(page, "Skills", "claude");
  await expect(head).toHaveAccessibleName("Skills on claude: 2 picked");
  await head.click();
  const all = page.getByRole("menuitem", { name: "Select all skills" });
  await expect(all).toBeEnabled();
  await all.click();
  await expect(head).toHaveAccessibleName("Skills on claude: all");
  await head.click();
  await expect(all).toBeDisabled();
});

test("Ctrl-C stops an idle server immediately", async ({ dotcrate }) => {
  dotcrate.ctrlC();
  expect(await dotcrate.exited).not.toBeNull();
});
