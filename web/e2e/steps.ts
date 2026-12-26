import { expect, type Locator, type Page } from "@playwright/test";

// What a person does on the page, for the flows that are about something else.

/** The bar at the foot of every screen: the next step and its button. */
export const dock = (page: Page) => page.getByRole("region", { name: "Next step" });
export const notice = (page: Page) => page.getByTestId("notice");

export type Section = "Components" | "Sources" | "Runtimes" | "Install";
/** The link to a section; its text ends with what waits there, such as "2 need review". */
export const tab = (page: Page, name: Section) => page.getByRole("navigation", { name: "Sections" }).getByRole("link", { name: new RegExp(`^${name}`) });
export async function go(page: Page, name: Section): Promise<void> {
  await tab(page, name).click();
  await expect(page.getByRole("heading", { level: 1, name, exact: true })).toBeVisible();
}

/** The components in the list, by id: `<type>/<origin>/<name>`. */
export const rows = (page: Page) => page.locator("tr[data-id]");
export const row = (page: Page, id: string) => page.locator(`tr[data-id="${id}"]`);
/** What a search adds under a component. */
export const found = (page: Page, id: string) => page.locator(`tr[data-found="${id}"]`);
export const slot = (page: Page, name: string, runtime: string) => page.getByRole("checkbox", { name: `${name} on ${runtime}`, exact: true });

export async function openDetails(page: Page, name: string): Promise<Locator> {
  await page.getByRole("button", { name, exact: true }).click();
  const panel = page.getByTestId("details");
  await expect(panel).toHaveAccessibleName(`Details of ${name}`);
  return panel;
}

export const readToEnd = (page: Page) => page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));

/** Reads the review on screen to its end and approves it. */
export async function approve(page: Page, key: string): Promise<void> {
  const button = dock(page).getByRole("button", { name: `Approve ${key}` });
  await expect(button).toBeVisible();
  await readToEnd(page);
  await button.click();
  await expect(notice(page)).toContainText(`Approved ${key}.`);
}

/** Opens the review from the next step and approves the only component in it. */
export async function approveOnly(page: Page, key: string): Promise<void> {
  await go(page, "Components");
  await dock(page).getByRole("link", { name: "Review 1" }).click();
  await approve(page, key);
  await expect(page.getByRole("heading", { name: "All reviewed" })).toBeVisible();
}

/** The part of the install preview about one runtime, and one change in it. */
export const changesOn = (page: Page, runtime: string) => page.getByRole("region", { name: runtime, exact: true });
export const change = (page: Page, runtime: string, name: string) =>
  changesOn(page, runtime).getByTestId("change").filter({ has: page.getByText(name, { exact: true }) });

/** Installs what the preview on screen lists. */
export async function installShown(page: Page): Promise<void> {
  await dock(page).getByRole("button", { name: "Install", exact: true }).click();
  await expect(notice(page)).toContainText("Installed.");
}
export async function install(page: Page): Promise<void> {
  await go(page, "Install");
  await installShown(page);
}

/** Checks every source and waits for the answer. */
export async function check(page: Page): Promise<void> {
  await go(page, "Sources");
  await page.getByRole("button", { name: "Check for updates" }).click();
  await expect(page.getByTestId("job")).toHaveCount(0);
}
/** One source on the Sources screen. */
export const source = (page: Page, name: string) => page.getByRole("region", { name, exact: true });

/** Marks the change on screen as reviewed. */
export async function markReviewed(page: Page): Promise<void> {
  const mark = dock(page).getByRole("button", { name: "Mark reviewed" });
  await expect(mark).toBeVisible();
  await readToEnd(page);
  await mark.click();
}
