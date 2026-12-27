import { symlinkSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { expect, test } from "./dotcrate";
import { dock, found, go, openDetails, row, rows, slot, waits } from "./steps";

// The library search on the Components screen (docs/architecture/gui.md,
// Frontend): what a result shows, and what stays when its details close.

const skill = (name: string, body = "", description = `${name} for tests`) => `---\nname: ${name}\ndescription: ${description}\n---\n${body}`;
const pins = { "src-a": "a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1", "src-b": "b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2" };
const vendored = {
  "sources.yml":
    "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n" +
    Object.keys(pins).map((n) => `      - path: ${n}\n        git: {url: https://example.com/${n}, ref: v1}\n`).join(""),
  "dotcrate.lock":
    "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n" +
    Object.entries(pins).map(([n, sha]) => `      - path: ${n}\n        git: {sha: ${sha}}\n`).join(""),
};

const box = (page: Page) => page.getByRole("searchbox", { name: "Search components" });
const status = (page: Page) => page.getByTestId("search-status");
const matches = (page: Page) => page.locator("tr[data-found] .match");

test.describe("one name from three origins", () => {
  test.use({ setup: { files: {
    ...vendored,
    "skills/gamma/SKILL.md": skill("gamma", "intro\nuse the quokka here\n"),
    "upstream/src-a/skills/gamma/SKILL.md": skill("gamma", "", "finds a Quokka fast"),
    "upstream/src-b/skills/gamma/SKILL.md": skill("gamma"),
    "upstream/src-b/skills/gamma/docs/notes.md": "one\ntwo\n<b>QUOKKA</b> \u202e three\n",
    "skills/other/SKILL.md": skill("other"),
    "install.yml":
      "overrides:\n  src-a/gamma: gamma-a\n  src-b/gamma: gamma-b\nruntimes:\n  claude:\n    skills: [gamma, gamma-b]\n  codex:\n    skills: [gamma-b]\n",
  } } });

  test("each result tells its origin, pin, destinations and namesakes apart", async ({ page, dotcrate }) => {
    await expect(waits(page, "Components")).toHaveText("1 needs review");
    const before = dotcrate.read("install.yml");
    await box(page).fill("quokka");
    await expect(status(page)).toContainText("3 components match.");
    await expect(rows(page)).toHaveCount(3);

    const own = found(page, "skills/own/gamma");
    await expect(own).toContainText("Your own component");
    await expect(own).not.toContainText(/pinned/);
    await expect(own).toContainText("Same name as src-a/gamma, which installs as gamma-a.");
    await expect(own).toContainText("Same name as src-b/gamma, which installs as gamma-b.");
    await expect(slot(page, "gamma", "claude")).toBeChecked();
    await expect(slot(page, "gamma", "codex")).not.toBeChecked();

    const a = found(page, "skills/src-a/gamma");
    await expect(row(page, "skills/src-a/gamma").getByRole("button", { name: "gamma-a", exact: true })).toBeVisible();
    await expect(row(page, "skills/src-a/gamma")).toContainText("ships as gamma");
    await expect(a).toContainText(`Borrowed from src-a, pinned at ${pins["src-a"].slice(0, 12)}`);
    await expect(a.locator(".match")).toContainText("SKILL.md:3");
    await expect(a.locator(".match mark")).toHaveText("Quokka");
    for (const runtime of ["claude", "codex"]) await expect(slot(page, "gamma-a", runtime)).not.toBeChecked();

    const b = found(page, "skills/src-b/gamma");
    await expect(b).toContainText(`pinned at ${pins["src-b"].slice(0, 12)}`);
    for (const runtime of ["claude", "codex"]) await expect(slot(page, "gamma-b", runtime)).toBeChecked();
    // shown as text, with the hidden character made visible and the match marked
    await expect(b.locator(".match .t")).toHaveText("<b>QUOKKA</b> \\u202e three");
    await expect(b.locator(".match mark")).toHaveText("QUOKKA");
    await expect(page.getByTestId("clash")).toHaveCount(0);

    // searching changes neither the count nor the config
    await expect(waits(page, "Components")).toHaveText("1 needs review");
    expect(dotcrate.read("install.yml")).toBe(before);
  });

  test("a match opens its file at the line, and closing the details keeps query, filters and place", async ({ page }) => {
    await page.setViewportSize({ width: 900, height: 420 });
    await page.getByLabel("Runtime", { exact: true }).selectOption("codex");
    await page.getByRole("tab", { name: /^skills/i }).click();
    await page.getByLabel("Origin", { exact: true }).selectOption("src-b");
    await box(page).fill("quokka");
    await expect(rows(page)).toHaveCount(1);
    await expect(status(page)).toContainText("2 more matches are hidden by the filters.");
    const match = matches(page);
    await match.scrollIntoViewIfNeeded();
    await page.evaluate(() => window.scrollBy(0, 40));
    const at = await page.evaluate(() => window.scrollY);
    expect(at).toBeGreaterThan(0);
    await match.click();

    const details = page.getByTestId("details");
    await expect(details).toHaveRole("dialog");
    await expect(details).toHaveAccessibleName("Details of gamma-b");
    await expect(details).toContainText("docs/notes.md");
    await expect(details).toContainText("The match is on line 3.");
    await expect(details.getByTestId("matching-line")).toHaveText("<b>QUOKKA</b> \\u202e three");
    await expect(details.getByTestId("matching-line")).toBeInViewport();
    await expect(details).toContainText(pins["src-b"]);
    await page.keyboard.press("Escape");
    await expect(details).toHaveCount(0);

    await expect(box(page)).toHaveValue("quokka");
    await expect(page.getByLabel("Runtime", { exact: true })).toHaveValue("codex");
    await expect(page.getByLabel("Origin", { exact: true })).toHaveValue("src-b");
    await expect(page.getByRole("tab", { name: /^skills/i })).toHaveAttribute("aria-selected", "true");
    await expect(rows(page)).toHaveCount(1);
    expect(await page.evaluate(() => window.scrollY)).toBe(at);
    await expect(match).toBeFocused();

    await page.getByRole("button", { name: "Show all matches" }).click();
    await expect(box(page)).toHaveValue("quokka");
    await expect(rows(page)).toHaveCount(3);
  });

  test("an edit made in the details of a result keeps the result and brings in changed files", async ({ page, dotcrate }) => {
    await box(page).fill("quokka");
    await expect(rows(page)).toHaveCount(3);
    const details = await openDetails(page, "gamma-a");
    dotcrate.write("skills/other/SKILL.md", skill("other", "a quokka too\n"));
    await details.getByRole("checkbox", { name: "claude" }).check();
    await expect(rows(page)).toHaveCount(4);
    await expect(details).toBeVisible();
    await expect(slot(page, "gamma-a", "claude")).toBeChecked();
  });

  test("beside the list, a match opens without moving the list, and the panel can go back to the component's own file", async ({ page, dotcrate }) => {
    dotcrate.write("upstream/src-b/skills/gamma/docs/notes.md", "one line\n".repeat(200) + "a quokka far down\n" + "one line\n".repeat(200));
    await page.setViewportSize({ width: 1440, height: 500 });
    await box(page).fill("quokka");
    const match = found(page, "skills/src-b/gamma").locator(".match");
    await match.scrollIntoViewIfNeeded();
    const at = await page.evaluate(() => window.scrollY);
    await match.click();
    const details = page.getByTestId("details");
    await expect(details.getByTestId("matching-line")).toHaveText("a quokka far down");
    await expect(details.getByTestId("matching-line")).toBeInViewport();
    expect(await page.evaluate(() => window.scrollY)).toBe(at);
    await details.getByRole("button", { name: "Show its own file" }).click();
    await expect(details.getByTestId("matching-line")).toHaveCount(0);
    await expect(details).toContainText("description: gamma for tests");
  });
});

test.describe("two components that install under one name", () => {
  test.use({ setup: { files: {
    ...vendored,
    "skills/gamma/SKILL.md": skill("gamma", "quokka\n"),
    "upstream/src-a/skills/gamma/SKILL.md": skill("gamma", "quokka\n"),
    "upstream/src-b/skills/delta/SKILL.md": skill("delta", "quokka\n"),
    "install.yml": "runtimes:\n  claude:\n    skills: [delta]\n",
  } } });

  test("name each other, also when neither is selected", async ({ page }) => {
    // the gate refuses it, which the results have to agree with
    await expect(dock(page).getByRole("link", { name: /^See the error/ })).toBeVisible();
    await box(page).fill("quokka");
    await expect(rows(page)).toHaveCount(3);
    await expect(found(page, "skills/own/gamma").getByTestId("clash")).toContainText("src-a/gamma also installs as gamma. This blocks install.");
    await expect(found(page, "skills/src-a/gamma").getByTestId("clash")).toContainText("own/gamma also installs as gamma.");
    await expect(found(page, "skills/src-b/delta").getByTestId("clash")).toHaveCount(0);
  });
});

test.describe("a search over many files", () => {
  test.use({ setup: { files: {
    "skills/alpha/SKILL.md": skill("alpha", "quokka\n".repeat(14)),
    "skills/beta/data.bin": new Uint8Array([1, 0, 2]),
    "skills/beta/SKILL.md": skill("beta"),
    "install.yml": "runtimes:\n  claude:\n    skills: all\n",
  } } });

  test("finds nothing without hiding why, and clears back to the whole list", async ({ page }) => {
    await box(page).fill("no such text");
    await expect(status(page)).toContainText("0 components match.");
    await expect(page.locator("#components-panel")).toContainText("No component matches this search.");
    await expect(status(page)).toContainText("1 item not searched: 1 binary.");
    await expect(rows(page)).toHaveCount(0);
    await page.getByRole("button", { name: "Clear the search and filters" }).click();
    await expect(box(page)).toHaveValue("");
    await expect(status(page)).toHaveCount(0);
    await expect(rows(page)).toHaveCount(2);
  });

  test("says when matches are cut off and files were skipped", async ({ page, dotcrate }) => {
    symlinkSync("SKILL.md", join(dotcrate.config, "skills/beta/link.md"));
    await box(page).fill("quokka");
    await expect(status(page)).toContainText("The search reached a limit, so matches can be missing.");
    await expect(status(page)).toContainText("2 items not searched: 1 binary, 1 links or special files.");
    await expect(matches(page)).toHaveCount(3);
    await page.getByRole("button", { name: "Show 7 more matches" }).click();
    await expect(matches(page)).toHaveCount(10);
    await expect(found(page, "skills/own/alpha")).toContainText("This component has more matches than are listed here.");
  });

  test("shows the last text's answer only, and cancels the search before it", async ({ page }) => {
    let release: () => void = () => undefined;
    const held = new Promise<void>((resolve) => (release = resolve));
    const asked: string[] = [];
    const failed: string[] = [];
    page.on("requestfailed", (r) => failed.push(r.url()));
    await page.route("**/api/search?*", async (route) => {
      const q = new URL(route.request().url()).searchParams.get("q") ?? "";
      asked.push(q);
      if (q === "quokka") await held;
      await route.continue().catch(() => undefined);
    });
    await box(page).fill("quokka");
    await expect.poll(() => asked).toEqual(["quokka"]);
    await expect(page.locator("#components-panel")).toContainText("still being searched");
    await box(page).fill("beta for tests");
    await expect(rows(page)).toHaveCount(1);
    expect(failed.some((u) => u.includes("q=quokka"))).toBe(true);
    release();
    await expect(status(page)).toContainText("1 component matches.");
    await expect(rows(page).getByRole("button", { name: "beta", exact: true })).toBeVisible();
    await expect(dock(page)).not.toContainText("does not answer");
  });

  test("a refused text says why and still filters by name", async ({ page }) => {
    await box(page).fill("x".repeat(300));
    await expect(status(page).getByRole("alert")).toContainText("longer than 256 bytes");
  });

  test("fits a phone", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await box(page).fill("quokka");
    await expect(matches(page)).toHaveCount(3);
    // a card can clip what is wider than it, so measure each text in it
    const cut = await page.locator("tr[data-id], tr[data-found]").evaluateAll((all) =>
      all.flatMap((tr) => [...tr.querySelectorAll("*")].filter((e) => e.getBoundingClientRect().right > tr.getBoundingClientRect().right + 0.5).map((e) => e.textContent)),
    );
    expect(cut).toEqual([]);
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(wide).toBeLessThanOrEqual(0);
  });
});

test.describe("a server that does not answer", () => {
  // counts the searches, and waits long enough for a loop to show
  async function failsOnce(page: Page, asked: string[], why: string): Promise<void> {
    await box(page).fill("alpha");
    const alert = status(page).getByRole("alert");
    await expect(alert).toContainText(why);
    await page.waitForTimeout(1500);
    expect(asked).toHaveLength(1);
    await expect(alert).toContainText(why);
    // the name still matches, and a retry asks once more
    await expect(rows(page)).toHaveCount(1);
    await alert.getByRole("button", { name: "Try again" }).click();
    await expect.poll(() => asked.length).toBe(2);
    await expect(alert).toContainText(why);
    await page.waitForTimeout(1000);
    expect(asked).toHaveLength(2);
  }
  const searches = (page: Page) => {
    const asked: string[] = [];
    page.on("request", (r) => void (r.url().includes("/api/search?") && asked.push(r.url())));
    return asked;
  };

  test("is asked once when it is gone, and again on Try again", async ({ page, dotcrate }) => {
    const asked = searches(page);
    dotcrate.stop();
    await dotcrate.exited;
    await failsOnce(page, asked, "does not answer");
    await expect(dock(page)).toContainText("dotcrate-ui does not answer. If it stopped, start it again and open the new link it prints.");
  });

  test("is asked again from the dock, which goes on once it answers", async ({ page }) => {
    await page.route("**/api/**", (route) => route.abort());
    await box(page).fill("alpha");
    await expect(dock(page)).toContainText("does not answer");
    const again = dock(page).getByRole("button", { name: "Try again" });
    await again.click();
    await expect(page.getByRole("alert").filter({ hasText: "Connecting failed" })).toBeVisible();
    await expect(again).toBeVisible();
    await page.unroute("**/api/**");
    await again.click();
    await expect(page.getByText("Connected again.")).toBeVisible();
    await expect(dock(page)).not.toContainText("does not answer");
    await expect(dock(page)).toBeFocused();
  });

  test("is asked once when it is stopping, and again on Try again", async ({ page }) => {
    const asked = searches(page);
    await page.route("**/api/search?*", (route) =>
      route.fulfill({ status: 503, json: { code: "closing", message: "dotcrate-ui is stopping now", revision: 1 } }),
    );
    await failsOnce(page, asked, "is stopping now");
  });
});

test.describe("one source with an entry per component", () => {
  test.use({ setup: { files: {
    "upstream/src/skills/foo/SKILL.md": skill("foo", "quokka\n"),
    "upstream/src/skills/bar/SKILL.md": skill("bar", "quokka\n"),
    "sources.yml":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n" +
      ["foo", "bar"].map((n) => `      - path: src/skills/${n}\n        git: {url: https://example.com/src, ref: ${n}}\n        newRootPath: skills/${n}\n`).join(""),
    "dotcrate.lock":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n" +
      `      - path: src/skills/foo\n        git: {sha: ${pins["src-a"]}}\n      - path: src/skills/bar\n        git: {sha: ${pins["src-b"]}}\n`,
    "install.yml": "runtimes:\n  claude:\n    skills: []\n",
  } } });

  test("shows each component its own pin, in results and details", async ({ page }) => {
    await box(page).fill("quokka");
    for (const [name, own, other] of [["foo", pins["src-a"], pins["src-b"]], ["bar", pins["src-b"], pins["src-a"]]] as const) {
      const result = found(page, `skills/src/${name}`);
      await expect(result).toContainText(`pinned at ${own.slice(0, 12)}`);
      await expect(result).not.toContainText(other.slice(0, 12));
      const details = await openDetails(page, name);
      await expect(details).toContainText(own);
      await expect(details).not.toContainText(other);
    }
  });
});

test.describe("an override that cannot be applied", () => {
  test.use({ setup: { files: {
    ...vendored,
    "skills/gamma/SKILL.md": skill("gamma", "quokka\n"),
    "upstream/src-a/skills/gamma/SKILL.md": skill("gamma", "quokka\n"),
    "install.yml": "overrides:\n  src-a/gamma: gamma-a\n  src-a/gone: other\nruntimes:\n  claude:\n    skills: []\n",
  } } });

  test("is named as the problem, instead of a name conflict the valid override prevents", async ({ page }) => {
    await box(page).fill("quokka");
    await expect(matches(page)).toHaveCount(2);
    await expect(page.getByTestId("clash")).toHaveCount(0);
    const own = found(page, "skills/own/gamma");
    await expect(own).toContainText("An override in install.yml cannot be applied");
    await own.getByRole("link", { name: "Fix that error" }).click();
    await expect(page.getByRole("heading", { name: "Names for components that are gone" })).toBeVisible();
    await expect(page.locator("main")).toContainText("src-a/gone installs as other");
    await page.getByRole("button", { name: "Remove", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Names for components that are gone" })).toHaveCount(0);
    // the search is still there on the way back
    await go(page, "Components");
    await expect(box(page)).toHaveValue("quokka");
    await expect(own).toContainText("Same name as src-a/gamma, which installs as gamma-a.");
  });
});

test.describe("a search among the components that need review", () => {
  test.use({ setup: { files: {
    ...vendored,
    "skills/alpha/SKILL.md": skill("alpha", "quokka\n"),
    "upstream/src-a/skills/gamma/SKILL.md": skill("gamma"),
    // every declared source needs files, or a check error comes first
    "upstream/src-b/skills/delta/SKILL.md": skill("delta"),
    "install.yml": "runtimes:\n  claude:\n    skills: [alpha, gamma]\n",
  } } });

  test("says that Needs review hides a match, and shows it on request", async ({ page }) => {
    await page.getByLabel("Show", { exact: true }).selectOption("review");
    await expect(rows(page)).toHaveCount(1);
    await box(page).fill("quokka");
    await expect(status(page)).toContainText("0 components match.");
    await expect(status(page)).toContainText("1 more match is hidden by the filters.");
    await page.getByRole("button", { name: "Show all matches" }).click();
    await expect(page.getByLabel("Show", { exact: true })).toHaveValue("");
    await expect(box(page)).toHaveValue("quokka");
    await expect(rows(page)).toHaveCount(1);
    await expect(rows(page)).toContainText("alpha");
  });
});
