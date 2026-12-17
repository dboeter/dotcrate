import { expect, test } from "./dotcrate";

test("toggle a component saves immediately and installs cleanly", async ({ page, dotcrate }) => {
  await page.getByRole("button", { name: "Edit destinations" }).click();
  const box = page.getByRole("checkbox", { name: "alpha on claude" });
  await expect(box).toBeChecked();
  await box.uncheck();
  await expect(box).not.toBeChecked();

  // The manifest on disk updates without a save step, keeping comments
  // intact. The checkbox turns before the save ends, so wait for the file.
  await expect.poll(() => dotcrate.read("install.yml")).toMatch(/exclude:[\s\S]*alpha/);
  expect(dotcrate.read("install.yml")).toContain("# header kept");

  // Install is the one explicit apply step.
  await page.getByRole("button", { name: "Preview install" }).first().click();
  await page.getByRole("button", { name: "Install", exact: true }).click();
  await expect(page.getByTestId("notice")).toContainText("Installed.");
  await page.getByRole("button", { name: "View report" }).click();
  await expect(page.getByTestId("report")).toContainText("install");
  await expect(page.getByTestId("report")).toContainText("done");
});

test("unchecking the last selected component on an all-list works cleanly, and Select all stays available after re-ticking", async ({ page, dotcrate }) => {
  await page.getByRole("button", { name: "Edit destinations" }).click();
  const a = page.getByRole("checkbox", { name: "alpha on claude" });
  const b = page.getByRole("checkbox", { name: "beta on claude" });
  // Click both in sequence without waiting for the first save to settle.
  await a.click();
  await b.click();
  await expect(a).not.toBeChecked();
  await expect(b).not.toBeChecked();
  await expect(page.getByTestId("notice")).toHaveCount(0);
  await expect.poll(() => dotcrate.read("install.yml")).toContain("skills: []");

  // Re-ticking both leaves a literal list, so Select all stays enabled to return to all: true.
  await a.check();
  await b.check();
  const selectAll = page.locator(".matrix th.rt", { hasText: "claude" }).getByRole("button", { name: "Select all" });
  await expect(selectAll).toBeEnabled();
  await selectAll.click();
  await expect(selectAll).toBeDisabled();
});

test("Ctrl-C stops an idle server immediately", async ({ dotcrate }) => {
  dotcrate.ctrlC();
  expect(await dotcrate.exited).not.toBeNull();
});
