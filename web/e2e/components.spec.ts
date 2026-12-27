import { existsSync, readFileSync, symlinkSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "./dotcrate";
import { approve, approveOnly, changesOn, dock, go, install, openDetails, row, slot, waits } from "./steps";

// The list of components, what a click on a runtime does, and the queue of
// reviews it can fill (docs/plans/component-first-ui.md, acceptance cases
// 2, 6 and 7).

const skill = (name: string, body = "") => `---\nname: ${name}\ndescription: ${name} for tests\n---\n${body}`;
const sourcesYML = (...names: string[]) =>
  "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n" +
  names.map((n) => `      - path: ${n}\n        git: {url: https://example.com/${n}, ref: v1}\n`).join("");
const lockYML = (...names: string[]) =>
  "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n" +
  names.map((n) => `      - path: ${n}\n        git: {sha: aaaa}\n`).join("");

test.describe("one name from two sources", () => {
  test.use({ setup: { files: {
    "upstream/src-a/skills/gamma/SKILL.md": skill("gamma", "from a\n"),
    "upstream/src-b/skills/gamma/SKILL.md": skill("gamma", "from b\n"),
    "sources.yml": sourcesYML("src-a", "src-b"),
    "dotcrate.lock": lockYML("src-a", "src-b"),
    "install.yml": "overrides:\n  src-b/gamma: gamma-b\nruntimes:\n  claude:\n    skills: all\n  codex:\n    skills: [gamma-b]\n",
  } } });

  test("each has its own review, one follows the other, and a rename adds none", async ({ page, dotcrate }) => {
    const b = row(page, "skills/src-b/gamma");
    await expect(waits(page, "Components")).toHaveText("2 need review");
    await expect(b).toContainText("ships as gamma");

    // a rename changes the shown name only
    const details = await openDetails(page, "gamma-b");
    await details.getByRole("textbox", { name: "Installed name" }).fill("gamma-two");
    await details.getByRole("button", { name: "Rename" }).click();
    await expect.poll(() => dotcrate.read("install.yml")).toContain("src-b/gamma: gamma-two");
    await expect(b.getByRole("button", { name: "gamma-two", exact: true })).toBeVisible();
    await expect(waits(page, "Components")).toHaveText("2 need review");

    // approving one leaves the other, also when both ship the same name
    await b.getByRole("link", { name: "Review" }).click();
    const review = page.getByTestId("review");
    await expect(review).toContainText("from b");
    await expect(review).not.toContainText("from a");
    await approve(page, "src-b/gamma");
    await expect(dock(page)).toBeFocused();
    await expect(waits(page, "Components")).toHaveText("1 needs review");
    // the queue opens the other one by itself
    await expect(review).toContainText("from a");
    await expect(page.getByRole("navigation", { name: "Components to review" })).toContainText("1 left to review");
    await approve(page, "src-a/gamma");
    await expect(page.getByRole("heading", { name: "All reviewed" })).toBeVisible();
    await expect(waits(page, "Components")).toHaveCount(0);

    // a rename of an approved component asks for no new review
    await go(page, "Components");
    const again = await openDetails(page, "gamma-two");
    await again.getByRole("textbox", { name: "Installed name" }).fill("gamma-three");
    await again.getByRole("button", { name: "Rename" }).click();
    await expect.poll(() => dotcrate.read("install.yml")).toContain("src-b/gamma: gamma-three");
    await expect(b.getByRole("button", { name: "gamma-three", exact: true })).toBeVisible();
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
    await expect(waits(page, "Components")).toHaveCount(0);
  });
});

test.describe("details of a component", () => {
  test.use({ setup: { files: {
    "skills/alpha/SKILL.md": skill("alpha"),
    "upstream/src-a/skills/gamma/SKILL.md": skill("gamma"),
    "sources.yml": sourcesYML("src-a"),
    "dotcrate.lock": lockYML("src-a"),
    "install.yml": "runtimes:\n  claude:\n    skills: [alpha]\n  codex:\n    skills: []\n",
  } } });

  test("only clearing the last destination removes the review a selection added", async ({ page }) => {
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
    const details = await openDetails(page, "gamma");
    const claude = details.getByRole("checkbox", { name: "claude" });
    const codex = details.getByRole("checkbox", { name: "codex" });
    await expect(details).toContainText("That is needed once a runtime selects it.");
    await expect(details).not.toContainText("blocks install");

    await claude.check();
    // the saved selection shows its consequence where it was made
    await expect(details).toContainText("It needs your review, and that blocks install.");
    await details.getByText(/more runtimes, not in use/).click();
    await codex.check();
    await expect(waits(page, "Components")).toHaveText("1 needs review");
    await claude.uncheck();
    await expect(claude).not.toBeChecked();
    await expect(details).toContainText("It needs your review, and that blocks install.");
    await expect(waits(page, "Components")).toHaveText("1 needs review");
    await codex.uncheck();
    await expect(details).not.toContainText("blocks install");
    await expect(waits(page, "Components")).toHaveCount(0);
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
  });

  test("a refused component is an error and no review, and each place that names it leads to its runtimes", async ({ page, dotcrate }) => {
    symlinkSync("SKILL.md", join(dotcrate.config, "upstream/src-a/skills/gamma/link.md"));
    await page.getByRole("button", { name: "Refresh" }).click();
    const details = await openDetails(page, "gamma");
    // said before a runtime selects it too, so nobody has to find out
    await expect(details).toContainText("It cannot be approved, and selecting it would block install:");
    await expect(details).toContainText("link.md");
    await expect(details).not.toContainText("You have not approved these files.");
    await details.getByRole("link", { name: "Read the refusal" }).click();
    await expect(page.getByTestId("review")).toContainText("This cannot be approved:");
    await page.goBack();
    await details.getByRole("checkbox", { name: "claude" }).check();
    await expect(details).toContainText("It cannot be approved, and that blocks install:");
    await expect(details).toContainText("link.md");
    // nobody can finish a review of it, so none is asked for
    await expect(waits(page, "Components")).toHaveCount(0);
    await expect(waits(page, "Install")).toHaveText("1 error");
    await row(page, "skills/src-a/gamma").getByRole("link", { name: "See refusal" }).click();
    await expect(page.getByTestId("review")).toContainText("This cannot be approved:");
    await expect(page.getByRole("navigation", { name: "Components to review" })).toContainText("1 cannot be approved");
    await expect(dock(page)).toContainText("It cannot be approved, and nothing installs while a runtime takes it.");
    await expect(page.getByRole("button", { name: /^Approve/ })).toHaveCount(0);
    await dock(page).getByRole("link", { name: "Choose its runtimes" }).click();
    await expect(details).toHaveAccessibleName("Details of gamma");

    // the checks lead there too
    await details.getByRole("button", { name: "Close details" }).click();
    await dock(page).getByRole("link", { name: "See the error" }).click();
    await page.getByTestId("findings").getByRole("link", { name: "See gamma" }).click();
    await details.getByRole("checkbox", { name: "claude" }).uncheck();
    await expect(waits(page, "Install")).toHaveText("1 change");
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
    // the address opened the details once, and does not hold them open
    await details.getByRole("button", { name: "Close details" }).click();
    await page.reload();
    await expect(row(page, "skills/src-a/gamma")).toBeVisible();
    await expect(details).toHaveCount(0);
  });

  test("an own component goes from selection to install without a review, and its edited copy opens its files", async ({ page, dotcrate }) => {
    const details = await openDetails(page, "alpha");
    await expect(details).toContainText("Skill, your own");
    await details.getByText(/more runtimes, not in use/).click();
    await details.getByRole("checkbox", { name: "codex" }).check();
    await expect.poll(() => dotcrate.read("install.yml")).toMatch(/codex:\s+skills: \[alpha\]/);
    await expect(waits(page, "Components")).toHaveCount(0);
    await install(page);
    const installed = join(dotcrate.home, ".claude/skills/alpha/SKILL.md");
    expect(existsSync(installed)).toBe(true);
    await go(page, "Components");
    for (const runtime of ["claude", "codex"]) await expect(slot(page, "alpha", runtime)).toHaveAttribute("title", "In place");

    // one runtime's copy changes: only that destination is marked
    dotcrate.write("../home/.claude/skills/alpha/SKILL.md", readFileSync(installed, "utf8") + "edited in place\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(slot(page, "alpha", "claude")).toHaveAttribute("title", "Changes with the next install");
    await expect(slot(page, "alpha", "codex")).toHaveAttribute("title", "In place");
    await expect(waits(page, "Install")).toHaveText("1 change");
    await openDetails(page, "alpha");
    await details.getByRole("button", { name: "SKILL.md" }).click();
    await expect(page.getByRole("dialog", { name: /^What the next install changes/ })).toContainText("edited in place");
  });

  test("on a wide window the details stand beside the list, which stays usable", async ({ page, dotcrate }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const details = await openDetails(page, "gamma");
    await expect(details).toHaveRole("complementary");
    await slot(page, "gamma", "claude").check();
    await expect.poll(() => dotcrate.read("install.yml")).toContain("gamma");
    await expect(details.getByRole("checkbox", { name: "claude" })).toBeChecked();
    // another component takes the panel over, without a close in between
    await openDetails(page, "alpha");
    await expect(details).toContainText("alpha for tests");
    await details.getByRole("button", { name: "Close details" }).click();
    await expect(details).toHaveCount(0);
    await expect(page.getByRole("button", { name: "alpha", exact: true })).toBeFocused();
  });
});

test.describe("a large library with every runtime in use", () => {
  const names = Array.from({ length: 60 }, (_, i) => `skill-${String(i).padStart(2, "0")}`);
  const runtimes = ["antigravity", "claude", "codex", "freehand", "opencode", "pi"];
  test.use({ setup: { files: {
    ...Object.fromEntries(names.map((n) => [`skills/${n}/SKILL.md`, skill(n)])),
    "install.yml": "runtimes:\n" + runtimes.map((r) => `  ${r}:\n    skills: all\n`).join(""),
  } } });

  // beside the list the details take a third of its width, and over it none
  for (const [width, role] of [[1440, "complementary"], [1280, "complementary"], [1120, "dialog"]] as const) {
    test(`on a window of ${width} px the details leave the row that was clicked where it is`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      const name = page.getByRole("button", { name: "skill-45", exact: true });
      await name.scrollIntoViewIfNeeded();
      const top = async () => (await name.boundingBox())!.y;
      const before = await top();
      const details = await openDetails(page, "skill-45");
      await expect(details).toHaveRole(role);
      expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(1);
      // the names of the runtimes still stand above the slots
      await expect(page.getByRole("columnheader", { name: "antigravity" })).toBeInViewport();
      await details.getByRole("button", { name: "Close details" }).click();
      await expect(details).toHaveCount(0);
      expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(1);
      await expect(name).toBeFocused();
    });
  }

  test("a name in the install preview opens its details, with its row in sight", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await go(page, "Install");
    await changesOn(page, "claude").getByRole("link", { name: "skill-45", exact: true }).click();
    const details = page.getByTestId("details");
    const name = page.getByRole("button", { name: "skill-45", exact: true });
    await expect(details).toHaveRole("complementary");
    await expect(slot(page, "skill-45", "claude")).toBeInViewport();
    await expect(name).toBeFocused();
    await page.goBack();
    await expect(page.getByRole("heading", { level: 1, name: "Install" })).toBeVisible();

    // where the details cover the list, closing them leads to the row too
    await page.setViewportSize({ width: 390, height: 844 });
    await changesOn(page, "claude").getByRole("link", { name: "skill-45", exact: true }).click();
    await expect(details.getByRole("button", { name: "Close details" })).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(details).toHaveCount(0);
    await expect(name).toBeFocused();
    await expect(slot(page, "skill-45", "claude")).toBeInViewport();
  });

  test("an address brings its component into the list, also when a filter or a search left it out", async ({ page }) => {
    const name = page.getByRole("button", { name: "skill-45", exact: true });
    const runtime = page.getByLabel("Runtime", { exact: true });
    const search = page.getByLabel("Search components");
    const follow = async () => {
      await go(page, "Install");
      await changesOn(page, "claude").getByRole("link", { name: "skill-45", exact: true }).click();
      await expect(page.getByTestId("details")).toHaveAccessibleName("Details of skill-45");
      await expect(name).toBeFocused();
      await expect(slot(page, "skill-45", "claude")).toBeInViewport();
    };
    await runtime.selectOption("claude");
    await search.fill("skill");
    await follow();
    // what has it in the list stays
    await expect(runtime).toHaveValue("claude");
    await expect(search).toHaveValue("skill");
    await search.fill("skill-12");
    await expect(name).toHaveCount(0);
    await follow();
    await expect(search).toHaveValue("");
  });
});

test.describe("an update made in a terminal", () => {
  test.use({ setup: {
    files: {
      "upstream/src-a/skills/gamma/SKILL.md": skill("gamma", "version one\n"),
      "sources.yml": sourcesYML("src-a"),
      "dotcrate.lock": lockYML("src-a"),
      "install.yml": "runtimes:\n  claude:\n    skills: all\n",
    },
    vendir: [
      "set -eu",
      'echo run >>"$HOME/vendir-runs"',
      "sed -i 's/sha: aaaa/sha: ffffffffffffffffffffffffffffffffffffffff/' dotcrate.lock",
      "mkdir -p upstream/src-a/skills/gamma",
      "printf '%s\\n' '---' 'name: gamma' 'description: gamma for tests' '---' 'version two' >upstream/src-a/skills/gamma/SKILL.md",
    ].join("\n"),
  } });

  test("opens in the review queue and is approved without a second fetch", async ({ page, dotcrate }) => {
    await approveOnly(page, "src-a/gamma");
    await expect(waits(page, "Components")).toHaveCount(0);

    dotcrate.cli("update");
    const runs = () => readFileSync(join(dotcrate.home, "vendir-runs"), "utf8");
    expect(runs()).toBe("run\n");
    await page.getByRole("button", { name: "Refresh" }).click();
    // the queue is still on screen, and takes the new version up by itself
    const review = page.getByTestId("review");
    await expect(review).toContainText("Changes since the copy you approved,");
    await expect(review.locator(".line.del", { hasText: "version one" })).toBeVisible();
    await expect(review.locator(".line.add", { hasText: "version two" })).toBeVisible();
    await approve(page, "src-a/gamma");
    await expect(waits(page, "Components")).toHaveCount(0);
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
    expect(runs()).toBe("run\n");
  });
});

test.describe("a long list", () => {
  const names = Array.from({ length: 60 }, (_, i) => `skill-${String(i).padStart(2, "0")}`);
  test.use({ setup: { files: {
    ...Object.fromEntries(names.map((n) => [`skills/${n}/SKILL.md`, skill(n)])),
    "install.yml": "runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: [skill-40]\n",
  } } });

  test("Back returns to the same place, with the filters as they were", async ({ page }) => {
    await page.getByLabel("Runtime", { exact: true }).selectOption("claude");
    await page.getByLabel("Search components").fill("skill");
    await expect(page.getByTestId("search-status")).toContainText("60 components match.");
    const forty = page.getByRole("button", { name: "skill-40", exact: true });
    await forty.scrollIntoViewIfNeeded();
    const at = await page.evaluate(() => window.scrollY);
    expect(at).toBeGreaterThan(0);
    // a Tab into the dock moves the focus, not the page
    await forty.focus();
    await page.keyboard.press("Tab");
    await page.waitForTimeout(100);
    expect(await page.evaluate(() => window.scrollY)).toBe(at);
    await dock(page).getByRole("link", { name: "Preview install" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Install" })).toBeVisible();
    await page.goBack();
    await expect(forty).toBeInViewport();
    expect(await page.evaluate(() => window.scrollY)).toBe(at);
    await expect(page.getByLabel("Runtime", { exact: true })).toHaveValue("claude");
    await expect(page.getByLabel("Search components")).toHaveValue("skill");
  });

  test("the arrow keys walk the slots as one Tab stop, and the slot in use stays in sight", async ({ page }) => {
    const first = slot(page, "skill-00", "claude");
    await first.focus();
    await page.keyboard.press("ArrowRight");
    await expect(slot(page, "skill-00", "codex")).toBeFocused();
    for (let i = 0; i < 40; i++) await page.keyboard.press("ArrowDown");
    const forty = slot(page, "skill-40", "codex");
    await expect(forty).toBeFocused();
    // neither the names of the runtimes nor the next step covers it
    const seen = () => page.evaluate(() => {
      const el = document.activeElement!;
      const r = el.getBoundingClientRect();
      return [r.top + 1, r.bottom - 1].every((y) => document.elementFromPoint(r.left + r.width / 2, y) === el);
    });
    await expect.poll(seen).toBe(true);
    for (let i = 0; i < 30; i++) await page.keyboard.press("ArrowUp");
    await expect.poll(seen).toBe(true);
    for (let i = 0; i < 30; i++) await page.keyboard.press("ArrowDown");

    await expect(forty).toBeChecked();
    await page.keyboard.press("Space");
    await expect(forty).not.toBeChecked();
    await expect(forty).toBeFocused();
    // one Tab leaves the list; Shift-Tab returns to the slot it left
    await page.keyboard.press("Tab");
    expect(await page.evaluate(() => !!document.activeElement?.closest("table"))).toBe(false);
    await page.keyboard.press("Shift+Tab");
    await expect(forty).toBeFocused();
  });
});
