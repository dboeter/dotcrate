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

/** What the link to a section says waits there, such as "2 need review"; nothing when nothing does. */
export const waits = (page: Page, name: Section) => tab(page, name).locator(".count");

/** The components in the list, by id: `<type>/<origin>/<name>`. */
export const rows = (page: Page) => page.locator("tr[data-id]");
export const row = (page: Page, id: string) => page.locator(`tr[data-id="${id}"]`);
/** What a search adds under a component. */
export const found = (page: Page, id: string) => page.locator(`tr[data-found="${id}"]`);
export const slot = (page: Page, name: string, runtime: string) => page.getByRole("checkbox", { name: `${name} on ${runtime}`, exact: true });

/** What a runtime takes of one type, as the head of its column says it; it opens the actions. */
export const rule = (page: Page, types: string, runtime: string) => page.getByRole("button", { name: new RegExp(`^${types} on ${runtime}:`) });

export async function openDetails(page: Page, name: string): Promise<Locator> {
  await page.getByRole("button", { name, exact: true }).click();
  const panel = page.getByTestId("details");
  await expect(panel).toHaveAccessibleName(`Details of ${name}`);
  return panel;
}

/** Approves the review on screen. */
export async function approve(page: Page, key: string): Promise<void> {
  await dock(page).getByRole("button", { name: `Approve ${key}` }).click();
  await expect(notice(page)).toContainText(`Approved ${key}.`);
}

/** Opens what a page shows in a second tab, as a person does with its address. */
export async function secondTab(page: Page): Promise<Page> {
  const other = await page.context().newPage();
  const key = await page.evaluate(() => JSON.stringify(Object.entries(sessionStorage)));
  await other.addInitScript((entries) => {
    for (const [k, v] of JSON.parse(entries) as [string, string][]) sessionStorage.setItem(k, v);
  }, key);
  await other.goto(page.url());
  return other;
}

/** Keeps the page from hearing how its next job ends, until the answer is let go. */
export async function holdJob(page: Page): Promise<() => void> {
  let letGo!: () => void;
  const held = new Promise<void>((done) => (letGo = done));
  await page.route("**/api/jobs/*/events", async (route) => {
    await held;
    await route.continue();
  }, { times: 1 });
  return letGo;
}

/** A person's double click: the second one lands where the first did, whatever stands there by then. */
export async function twice(page: Page, target: Locator): Promise<void> {
  await expect(target).toBeEnabled();
  await target.scrollIntoViewIfNeeded();
  const box = (await target.boundingBox())!;
  const [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
  await page.mouse.click(x, y);
  await page.waitForTimeout(160);
  await page.mouse.click(x, y);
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

/** Opens the file behind the first installed file of a component, from the list of all files. */
export async function openSource(page: Page, name: string): Promise<Locator> {
  await go(page, "Install");
  await page.getByRole("link", { name: /^All files/ }).click();
  await page.locator("summary", { hasText: name }).first().click();
  await page.getByRole("button", { name: "Source", exact: true }).first().click();
  const drawer = page.getByRole("dialog", { name: /^Source file:/ });
  await expect(drawer.getByRole("button", { name: "Close" })).toBeFocused();
  return drawer;
}

/** Checks every source and waits for the answer. */
export async function check(page: Page): Promise<void> {
  await go(page, "Sources");
  await page.getByRole("button", { name: "Check for updates" }).click();
  await expect(page.getByTestId("job")).toHaveCount(0);
}
/** One source on the Sources screen. */
export const source = (page: Page, name: string) => page.getByRole("region", { name, exact: true });

/** Marks the change of one component in the update on screen reviewed. */
export async function markReviewed(page: Page, name: string): Promise<void> {
  await expect(page.getByTestId("review").getByRole("heading", { level: 2 })).toHaveText(new RegExp(`/${name}$`));
  await dock(page).getByRole("button", { name: "Mark reviewed" }).click();
  await expect(page.getByTestId("changed").filter({ has: page.getByText(name, { exact: true }) })).toContainText(", reviewed");
}
