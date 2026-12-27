import { createHash } from "node:crypto";
import { existsSync, readFileSync, symlinkSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import type { JobsResponse } from "../src/api/types";
import { expect, test } from "./dotcrate";
import { approve, approveOnly, change, check, dock, go, holdJob, install, installShown, markReviewed, notice, openDetails, row, rows, secondTab, slot, source, waits } from "./steps";

const gamma = "upstream/src-a/skills/gamma";

function vendored(extra: Record<string, string | Uint8Array> = {}): Record<string, string | Uint8Array> {
  return {
    "skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha skill for tests\n---\n",
    [`${gamma}/SKILL.md`]: "---\nname: gamma\ndescription: gamma skill for tests\n---\n\n# Gamma\nline two\n",
    "sources.yml":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: https://example.com/a, ref: v1}\n",
    "dotcrate.lock":
      "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {sha: aaaa}\n",
    "install.yml": "runtimes:\n  claude:\n    skills: all\n",
    ...extra,
  };
}

/** Opens the review of gamma, which has the only one to do. */
async function review(page: Page) {
  await go(page, "Components");
  await dock(page).getByRole("link", { name: "Review 1" }).click();
  const r = page.getByTestId("review");
  await expect(r).toContainText("src-a/gamma");
  return r;
}

/** Lets the server answer one kind of consent late, and lists what the page sent. */
async function slowly(page: Page, verb: "approve" | "mark-reviewed"): Promise<string[]> {
  const sent: string[] = [];
  await page.route(`**/api/reviews/*/${verb}`, async (route) => {
    sent.push(route.request().url());
    await new Promise((r) => setTimeout(r, 300));
    await route.continue();
  });
  return sent;
}

const fileOf = (r: Locator, name: string) => r.getByTestId("file").filter({ has: r.page().getByText(name, { exact: true }) });
const apply = (page: Page) => dock(page).getByRole("button", { name: "Update source" });

const sha256 = (data: string | Uint8Array) => createHash("sha256").update(data).digest("hex");

test.describe("review", () => {
  test.use({ setup: { files: vendored() } });

  test("a review shows every file, and approving it leads to the install", async ({ page, dotcrate }) => {
    const r = await review(page);
    await expect(r).toContainText("You never approved an earlier version, so these are all of its files.");
    await expect(r).toContainText("Goes to claude.");
    await expect(fileOf(r, "SKILL.md").locator(".line", { hasText: "line two" })).toBeVisible();
    await expect(r).toContainText(/Your approval records this digest: \S{20,}/);
    await approve(page, "src-a/gamma");
    await expect(page.getByRole("heading", { name: "All reviewed" })).toBeVisible();

    // the next step is the install, right here
    await dock(page).getByRole("link", { name: "Preview install" }).click();
    await installShown(page);
    expect(existsSync(join(dotcrate.home, ".claude/skills/gamma/SKILL.md"))).toBe(true);
  });

  test("the review opens from the details without errors or busy races", async ({ page }) => {
    const details = await openDetails(page, "gamma");
    await details.getByRole("link", { name: "Review it" }).click();
    await expect(page.getByTestId("review")).toContainText("src-a/gamma");
    await expect(page.getByRole("alert")).toHaveCount(0);
  });

  test("an approval after the files changed is refused, and the new files need a new review", async ({ page, dotcrate }) => {
    await review(page);
    const button = dock(page).getByRole("button", { name: "Approve src-a/gamma" });
    dotcrate.write(`${gamma}/SKILL.md`, "---\nname: gamma\ndescription: changed behind the review\n---\n");
    await button.click();
    await expect(notice(page)).toContainText(/^Approve src-a\/gamma failed: .*changed/);
    await expect(page.getByRole("alert")).toContainText("changed");
    await expect(dock(page)).toContainText("The files changed after you opened this review.");
    await expect(button).toHaveCount(0);
    // one load: a second one is refused while the first runs, and its error would take the place of Approve
    let loads = 0;
    page.on("request", (r) => (loads += r.url().endsWith("/api/jobs/vet") ? 1 : 0));
    await dock(page).getByRole("button", { name: "Reload the review" }).press("Enter");
    await expect(page.getByTestId("review")).toContainText("changed behind the review");
    await expect(dock(page)).toBeFocused();
    await approve(page, "src-a/gamma");
    expect(loads).toBe(1);
  });

  test("an approval that fails for another reason blames no file, and can be tried again", async ({ page }) => {
    await page.route("**/api/reviews/*/approve", (route) => route.fulfill({ status: 409, json: { code: "locked", message: "held by another dotcrate", revision: 0 } }), { times: 1 });
    await review(page);
    const button = dock(page).getByRole("button", { name: "Approve src-a/gamma" });
    await button.click();
    await expect(notice(page)).toContainText("Approve src-a/gamma failed: held by another dotcrate");
    await expect(dock(page)).not.toContainText("The files changed");
    await button.click();
    await expect(notice(page)).toContainText("Approved src-a/gamma.");
  });

  test("a review that could not be loaded says why, and loads on request", async ({ page }) => {
    await page.route("**/api/jobs/vet", (route) => route.fulfill({ status: 500, json: { code: "internal", message: "out of reach", revision: 0 } }), { times: 1 });
    await go(page, "Components");
    await dock(page).getByRole("link", { name: "Review 1" }).click();
    await expect(page.getByText("The review could not be loaded: out of reach")).toBeVisible();
    await dock(page).getByRole("button", { name: "Reload the review" }).click();
    await expect(page.getByTestId("review")).toContainText("src-a/gamma");
    await approve(page, "src-a/gamma");
  });

  test("a review of what the config no longer selects says so, and a reload reads the config again", async ({ page, dotcrate }) => {
    dotcrate.write("install.yml", "runtimes:\n  claude:\n    skills: []\n");
    await dock(page).getByRole("link", { name: "Review 1" }).click();
    await expect(page.getByText("The review could not be loaded: your config changed after this page read it")).toBeVisible();
    await dock(page).getByRole("button", { name: "Reload the review" }).click();
    await expect(page.getByRole("heading", { name: "Nothing to review" })).toBeVisible();
  });

  test("a component that can never be approved can still be reviewed to read the refusal", async ({ page, dotcrate }) => {
    symlinkSync("SKILL.md", join(dotcrate.config, gamma, "link.md"));
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(notice(page)).toContainText("Reloaded the config.");
    await row(page, "skills/src-a/gamma").getByRole("link", { name: "See refusal" }).click();
    await expect(page.getByTestId("review")).toContainText("This cannot be approved:");
    await expect(page.getByTestId("review")).toContainText("link.md");
  });

  test("a file starts open, and its head folds it away", async ({ page }) => {
    const r = await review(page);
    const line = r.locator(".line", { hasText: "line two" });
    const head = r.getByRole("button", { name: "SKILL.md" });
    await expect(line).toBeVisible();
    await expect(head).toHaveAttribute("aria-expanded", "true");
    await head.click();
    await expect(line).toBeHidden();
    await expect(head).toHaveAttribute("aria-expanded", "false");
    await head.click();
    await expect(line).toBeVisible();
  });
});

test.describe("a review longer than the window", () => {
  test.use({ setup: { files: vendored({
    [`${gamma}/notes.txt`]: Array.from({ length: 160 }, (_, i) => `note ${i}\n`).join(""),
    "upstream/src-a/skills/delta/SKILL.md": "---\nname: delta\ndescription: a short one\n---\n",
  }) } });

  test("can be approved at once, by mouse or by keyboard", async ({ page }) => {
    await row(page, "skills/src-a/gamma").getByRole("link", { name: "Review" }).click();
    await expect(page.getByTestId("review")).toContainText("note 159");
    await dock(page).getByRole("button", { name: "Approve src-a/gamma" }).click();
    await expect(notice(page)).toContainText("Approved src-a/gamma.");
    // nobody scrolled, and the next one starts at its top too
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
    const next = dock(page).getByRole("button", { name: "Approve src-a/delta" });
    await expect(next).toBeEnabled();
    // Tab goes from the dock to its button
    await dock(page).focus();
    await page.keyboard.press("Tab");
    await expect(next).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("heading", { name: "All reviewed" })).toBeVisible();
  });

  test("the name of a file stays in sight below the bar at the top, also where that bar takes two lines", async ({ page }) => {
    await row(page, "skills/src-a/gamma").getByRole("link", { name: "Review" }).click();
    const notes = fileOf(page.getByTestId("review"), "notes.txt");
    const head = notes.getByRole("button").first();
    for (const width of [1280, 390, 320]) {
      await page.setViewportSize({ width, height: 700 });
      await notes.locator(".line", { hasText: "note 80" }).evaluate((line) => line.scrollIntoView({ block: "start" }));
      await expect
        .poll(async () => (await head.boundingBox())!.y - (await page.getByRole("banner").boundingBox())!.height, { message: `at ${width} px` })
        .toBeCloseTo(0, 0);
    }
  });

  test("Skip leaves a component for later", async ({ page }) => {
    await row(page, "skills/src-a/gamma").getByRole("link", { name: "Review" }).click();
    await expect(dock(page)).toContainText("src-a/gamma");
    await dock(page).getByRole("button", { name: "Skip" }).click();
    await expect(page.getByTestId("review")).toContainText("src-a/delta");
    await expect(waits(page, "Components")).toHaveText("2 need review");
    // the queue names both, and leads back
    await page.getByRole("navigation", { name: "Components to review" }).getByRole("link", { name: /^gamma/ }).click();
    await expect(page.getByTestId("review")).toContainText("src-a/gamma");
  });
});

test.describe("one click for one component", () => {
  test.use({ setup: { files: vendored({
    "upstream/src-a/skills/delta/SKILL.md": "---\nname: delta\ndescription: the second one\n---\n",
    "upstream/src-a/skills/epsilon/SKILL.md": "---\nname: epsilon\ndescription: the third one\n---\n",
  }) } });
  const approval = (page: Page, name: string) => dock(page).getByRole("button", { name: `Approve src-a/${name}` });

  test("a double click or a held key approves one, not the next one", async ({ page }) => {
    await dock(page).getByRole("link", { name: "Review 3" }).click();
    await expect(approval(page, "delta")).toBeEnabled();
    const at = (await approval(page, "delta").boundingBox())!;
    const spot = { x: at.x + at.width / 2, y: at.y + at.height / 2 };
    // the second click comes in the first frame that shows the next component
    const second = page.evaluate(
      ({ x, y }) =>
        new Promise<void>((done) => {
          const look = () => {
            const under = document.elementFromPoint(x, y)?.closest("button");
            if (under?.getAttribute("aria-label") !== "Approve src-a/epsilon") return void requestAnimationFrame(look);
            under.click();
            done();
          };
          look();
        }),
      spot,
    );
    await page.mouse.click(spot.x, spot.y);
    await second;
    await page.waitForTimeout(500);
    await expect(waits(page, "Components")).toHaveText("2 need review");

    await approval(page, "epsilon").focus();
    for (let i = 0; i < 30; i++) {
      await page.keyboard.down("Enter");
      await page.waitForTimeout(30);
    }
    await page.keyboard.up("Enter");
    await expect(waits(page, "Components")).toHaveText("1 needs review");
    await expect(approval(page, "gamma")).toBeEnabled();
  });

  test("a second click before the answer sends no second approval", async ({ page }) => {
    const sent = await slowly(page, "approve");
    await dock(page).getByRole("link", { name: "Review 3" }).click();
    await approval(page, "delta").dblclick();
    await expect(page.getByTestId("review")).toContainText("src-a/epsilon");
    await expect(notice(page)).toContainText("Approved src-a/delta.");
    expect(sent).toHaveLength(1);
  });

  const open = (page: Page, name: string) =>
    page.getByRole("navigation", { name: "Components to review" }).getByRole("link", { name: new RegExp(`^${name}`) }).click();

  test("an approval that takes long leaves the reader at the component they opened meanwhile", async ({ page }) => {
    await slowly(page, "approve");
    await dock(page).getByRole("link", { name: "Review 3" }).click();
    await approval(page, "delta").click();
    await open(page, "gamma");
    await expect(notice(page)).toContainText("Approved src-a/delta.");
    await page.waitForTimeout(200);
    await expect(page.getByTestId("review")).toContainText("src-a/gamma");
    await expect(approval(page, "gamma")).toBeEnabled();
  });

  test("a review that takes long to load says nothing about the one opened meanwhile", async ({ page, dotcrate }) => {
    await dock(page).getByRole("link", { name: "Review 3" }).click();
    await approve(page, "src-a/delta");
    // a new dotcrate-ui has no review to show yet, and loads the approved one on its own
    await dotcrate.restart(page);
    const letGo = await holdJob(page);
    await (await openDetails(page, "delta")).getByRole("link", { name: "Look at them again" }).click();
    await expect(page.getByTestId("job")).toBeVisible();
    await open(page, "gamma");
    letGo();
    await expect(page.getByTestId("review")).toContainText("src-a/gamma");
    await expect(approval(page, "gamma")).toBeEnabled();
    await expect(dock(page).getByRole("button", { name: "Reload the review" })).toHaveCount(0);
  });
});

test.describe("a review too long to open at once", () => {
  test.use({ setup: { files: vendored({
    [`${gamma}/a-notes.md`]: "a note\n".repeat(4990),
    [`${gamma}/b-run.sh`]: Array.from({ length: 60 }, (_, i) => `echo step ${i}\n`).join(""),
  }) } });

  test("says which files are closed, and can be approved with or without opening them", async ({ page }) => {
    const r = await review(page);
    const script = fileOf(r, "b-run.sh");
    await expect(r).toContainText("This review is long, so 1 file is still closed.");
    await expect(script).not.toContainText("echo step 0");
    await expect(dock(page).getByRole("button", { name: "Approve src-a/gamma" })).toBeEnabled();
    await r.getByRole("button", { name: "Open it" }).click();
    await expect(script).toContainText("echo step 59");
    await expect(r).not.toContainText("still closed");
    // closing it again is the reader's own doing, and stops nothing either
    await script.getByRole("button", { name: /b-run\.sh/ }).click();
    await expect(r).not.toContainText("still closed");
    await approve(page, "src-a/gamma");
  });
});

test.describe("binary", () => {
  const logo = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x00, 0x01, 0x02, 0xff]);
  test.use({ setup: { files: vendored({ [`${gamma}/logo.bin`]: logo }) } });

  test("a binary file shows its size and SHA-256", async ({ page }) => {
    const r = await review(page);
    await expect(fileOf(r, "logo.bin")).toContainText(`new: ${logo.length} bytes, SHA-256 ${sha256(logo)}`);
  });
});

test.describe("an update changes a reviewed file", () => {
  const binary = "bin\\000ary";
  test.use({
    setup: {
      files: vendored({ [`${gamma}/notes.txt`]: "text first\n" }),
      vendir: [
        "set -eu",
        'if echo " $* " | grep -q " --locked "; then',
        '  n=$(cat "$HOME/locks")',
        "else",
        '  n=$(cat "$HOME/locks" 2>/dev/null || echo 0); n=$((n+1)); echo $n >"$HOME/locks"',
        '  sha=$(printf "%040d" "$n" | tr 0 "$n")',
        '  sed -i "s/sha: [0-9a-f]*/sha: $sha/" dotcrate.lock',
        "fi",
        `mkdir -p ${gamma}`,
        `printf '%s\\r\\n' '---' 'name: gamma' 'description: gamma skill for tests' '---' '' '# Gamma' 'line two' >${gamma}/SKILL.md`,
        `if [ "$n" = "1" ]; then printf '${binary}' >${gamma}/notes.txt; else printf 'text again\\n' >${gamma}/notes.txt; fi`,
      ].join("\n"),
    },
  });

  test("a change of line ending alone shows, and a file that turned binary and back shows sizes and SHA-256", async ({ page }) => {
    await approveOnly(page, "src-a/gamma");
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();

    const r = page.getByTestId("review");
    await expect(r).toContainText("current files (approved)");
    const skill = fileOf(r, "SKILL.md");
    await expect(skill.locator(".line.del", { hasText: "line two" })).toBeVisible();
    await expect(skill.locator(".line.add", { hasText: "line two" })).toBeVisible();
    await expect(skill.locator(".line.add .eol").first()).toBeVisible();
    await expect(skill.locator(".line.del .eol")).toHaveCount(0);
    const notes = fileOf(r, "notes.txt");
    await expect(notes.locator(".line.del", { hasText: "text first" })).toBeVisible();
    const bin = new Uint8Array([0x62, 0x69, 0x6e, 0x00, 0x61, 0x72, 0x79]);
    await expect(notes).toContainText(`new: ${bin.length} bytes, SHA-256 ${sha256(bin)}`);
    await markReviewed(page, "gamma");
    await apply(page).click();
    await expect(notice(page)).toContainText("Source updated.");

    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    await expect(notes).toContainText(`old: ${bin.length} bytes, SHA-256 ${sha256(bin)}`);
    await expect(notes.locator(".line.add", { hasText: "text again" })).toBeVisible();
  });
});

test.describe("browse and add", () => {
  test.use({
    setup: {
      remote: {
        "skills/a/SKILL.md": "---\nname: a\ndescription: a skill from the remote\n---\n",
        "skills/b/SKILL.md": "---\nname: b\ndescription: b skill from the remote\n---\n",
      },
      vendir: [
        "set -e",
        "picks=$(sed -n 's|^ *- \\([^{]*/[^{/]*\\)/\\*\\*$|\\1|p' sources.yml)",
        '[ -n "$picks" ] || { echo "fake vendir: sources.yml includes no path" >&2; exit 1; }',
        '[ ! -e "$HOME/down" ] || { echo "the remote is down" >&2; exit 1; }',
        'for p in $picks; do mkdir -p "upstream/acme/$(dirname "$p")"; cp -r "$REMOTE_DIR/$p" "upstream/acme/$p"; done',
      ].join("\n"),
    },
  });

  async function browse(page: Page, url: string): Promise<void> {
    await go(page, "Sources");
    await page.getByRole("link", { name: "Add a repository" }).first().click();
    await page.getByLabel("Git URL").fill(url);
    await page.getByRole("button", { name: "Browse" }).click();
    await expect(page.getByText("a skill from the remote")).toBeVisible();
  }

  test("browse a local repository and add from it, and the new component waits for its review", async ({ page, dotcrate }) => {
    await browse(page, dotcrate.remote);
    await page.getByRole("checkbox", { name: "pick skills/b" }).check();
    await page.getByLabel("Source name").fill("acme");
    // what an add would do is named before it runs, and a look elsewhere loses no pick
    await expect(page.getByTestId("plan")).toHaveText("1 component picked: creates source acme");
    await page.getByRole("link", { name: "Back to sources" }).click();
    await expect(page.getByTestId("plan")).toHaveCount(0);
    await page.goBack();
    await expect(page.getByRole("checkbox", { name: "pick skills/b" })).toBeChecked();
    await expect(page.getByTestId("plan")).toHaveText("1 component picked: creates source acme");
    await dock(page).getByRole("button", { name: "Add 1 component" }).click();
    await expect(notice(page)).toContainText("Added 1 component.");
    expect(dotcrate.read("sources.yml")).toContain("acme");

    // the list opens on what is new, where the next choice is made
    await expect(page.getByLabel("Origin", { exact: true })).toHaveValue("acme");
    await expect(rows(page)).toHaveCount(1);
    await expect(row(page, "skills/acme/b")).toBeVisible();
    expect(existsSync(join(dotcrate.config, "upstream/acme/skills/b/SKILL.md"))).toBe(true);
    expect(existsSync(join(dotcrate.config, "upstream/acme/skills/a"))).toBe(false);
    await page.getByRole("button", { name: "Review 1" }).click();
    await expect(page.getByTestId("review")).toContainText("acme/b");

    // Reloading drops the browse result.
    await page.reload();
    await go(page, "Sources");
    await expect(source(page, "acme")).toBeVisible();
    await page.getByRole("link", { name: "Add a repository" }).first().click();
    await expect(page.getByRole("heading", { name: "Add from a repository" })).toBeVisible();
    await expect(page.getByText("a skill from the remote")).toHaveCount(0);
  });

  test("an add that ends on another screen says so there, and leaves the reader where they are", async ({ page, dotcrate }) => {
    const addAndLeave = async (skill: string) => {
      await browse(page, dotcrate.remote);
      await page.getByRole("checkbox", { name: `pick skills/${skill}` }).check();
      await page.getByLabel("Source name").fill("acme");
      const letGo = await holdJob(page);
      await dock(page).getByRole("button", { name: "Add 1 component" }).click();
      await go(page, "Install");
      letGo();
    };
    await addAndLeave("b");
    await expect(notice(page)).toHaveText(/^Added 1 component\./);
    await page.waitForTimeout(200);
    await expect(page.getByRole("heading", { level: 1, name: "Install" })).toBeVisible();

    writeFileSync(join(dotcrate.home, "down"), "");
    await addAndLeave("a");
    await expect(notice(page)).toHaveText(/^Add failed: [^]*the remote is down/);
    // the screen it was asked on has the whole report, until the next look at a repository
    await go(page, "Sources");
    await page.getByRole("link", { name: "Add a repository" }).click();
    const report = page.getByTestId("report");
    await expect(report).toContainText("the remote is down");
    await go(page, "Sources");
    await page.getByRole("button", { name: "Browse acme" }).click();
    await expect(page.getByText("a skill from the remote")).toBeVisible();
    await expect(report).toHaveCount(0);
  });

  test("what an add would do is asked again after a task that was in the way and a lost connection", async ({ page, dotcrate }) => {
    await browse(page, dotcrate.remote);
    let asked = 0;
    await page.route("**/api/browse/*/plan", (route) => {
      asked++;
      if (asked === 1) return route.fulfill({ status: 409, json: { revision: 1, code: "busy", message: "a job is running" } });
      if (asked === 2) return route.abort();
      return route.continue();
    });
    await page.getByRole("checkbox", { name: "pick skills/b" }).check();
    await expect(page.getByTestId("plan")).toHaveText(/^1 component picked: creates source /);
    await expect(dock(page).getByRole("button", { name: "Add 1 component" })).toBeEnabled();
    expect(asked).toBe(3);
  });

  test("what an add would do is asked again after another tab changed the config", async ({ page, dotcrate }) => {
    await browse(page, dotcrate.remote);
    const other = await secondTab(page);
    await go(other, "Components");
    const box = slot(other, "beta", "claude");
    const was = await box.isChecked();
    await box.click();
    await expect(box).toBeChecked({ checked: !was });

    await page.getByRole("checkbox", { name: "pick skills/b" }).check();
    await expect(page.getByTestId("plan")).toHaveText(/^1 component picked: creates source /);
    await expect(dock(page).getByRole("button", { name: "Add 1 component" })).toBeEnabled();
  });
});

test.describe("cancel", () => {
  // Ctrl-C reaches the whole terminal group. Let dotcrate-ui cancel the child
  // so sleep cannot exit on SIGINT before the server sees the signal.
  test.use({ setup: { files: vendored(), vendir: "trap '' INT; touch $HOME/vendir-ready; exec sleep 600" } });

  test("cancel a running update check with the button in the dock", async ({ page }) => {
    await go(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await expect(page.getByTestId("phase")).toHaveText("src-a");
    await page.getByTestId("job").getByRole("button", { name: "Cancel" }).click();
    await expect(page.getByTestId("job")).toHaveCount(0);
    await expect(notice(page)).toContainText("canceled");
  });

  test("cancel a running update check with Ctrl-C", async ({ page, dotcrate }) => {
    await go(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await expect(page.getByTestId("job")).toContainText("Checking for updates");
    await expect.poll(() => existsSync(join(dotcrate.home, "vendir-ready"))).toBe(true);
    const before = dotcrate.output.length;
    dotcrate.ctrlC();
    await dotcrate.waitFor(/cancelling updates; dotcrate-ui keeps running/, before);
    await expect(page.getByTestId("job")).toHaveCount(0);
    await expect(notice(page)).toContainText("canceled");
    expect(dotcrate.running).toBe(true);
  });

  test("a page reloaded during an update check shows the job and its cancel", async ({ page }) => {
    await go(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await expect(page.getByTestId("job")).toContainText("Checking for updates");
    await page.reload();
    const job = page.getByTestId("job");
    await expect(job).toContainText("Checking for updates");
    await job.getByRole("button", { name: "Cancel" }).click();
    await expect(job).toHaveCount(0);
  });
});

test.describe("check one source", () => {
  test.use({ setup: { files: vendored(), vendir: 'echo "$@" >"$HOME/vendir-args"' } });

  test("Check on a source runs in place without navigating away", async ({ page, dotcrate }) => {
    await go(page, "Sources");
    await page.getByRole("button", { name: "Check src-a" }).click();
    await expect(page.getByTestId("notice")).toContainText("Your config is unchanged.");
    await expect(page.getByRole("heading", { name: "Sources", level: 1 })).toBeVisible();
    const args = readFileSync(join(dotcrate.home, "vendir-args"), "utf8");
    expect(args).toContain("-d upstream/src-a");
    expect(args).not.toContain("--locked");
  });

  test("changing a source ref prompts to check for updates", async ({ page }) => {
    await go(page, "Sources");
    await page.getByRole("button", { name: "Change", exact: true }).click();
    await page.getByRole("textbox", { name: "git ref of src-a" }).fill("v2");
    await page.getByRole("button", { name: "Set", exact: true }).click();
    await expect(notice(page)).toHaveText("src-a now follows v2. Its files stay at the pin until you check for updates.");
    await expect(source(page, "src-a")).toContainText("v2");
    // the notice offers the check, beside the button of the source
    await expect(page.getByRole("button", { name: "Check src-a" })).toHaveCount(2);
  });
});

test.describe("uninstall", () => {
  test("a page reloaded during an uninstall shows the job without a cancel", async ({ page, dotcrate }) => {
    await install(page);
    const placed = join(dotcrate.home, ".claude/skills/alpha/SKILL.md");
    expect(existsSync(placed)).toBe(true);
    const release = await holdRun(page);

    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Uninstall…" }).click();
    await page.getByRole("group", { name: "Confirm uninstall" }).getByRole("button", { name: "Uninstall" }).click();
    await expect(page.getByTestId("job")).toBeVisible();
    await page.reload();
    const job = page.getByTestId("job");
    await expect(job).toContainText("Uninstalling");
    await expect(job.getByRole("button", { name: "Cancel" })).toHaveCount(0);

    release();
    await expect(job).toHaveCount(0);
    expect(existsSync(placed)).toBe(false);

    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Last run report" }).click();
    await expect(page.getByTestId("report")).toContainText("Uninstall done");
  });
});

/**
 * Keeps the next run job going for the page until the returned function is
 * called: nothing in an uninstall waits, so it is over before a reload. The
 * page gets no events of the job, and its question which job runs still names
 * it. The server's own answers are tested in internal/ui/jobs_test.go.
 */
async function holdRun(page: Page): Promise<() => void> {
  let release = (): void => undefined;
  let held = true;
  const released = new Promise<void>((resolve) => {
    release = () => {
      held = false;
      resolve();
    };
  });
  await page.route("**/api/jobs/*/events*", async (route) => {
    await released;
    await route.continue().catch(() => undefined); // a reload ended this request
  });
  await page.route("**/api/jobs/current", async (route) => {
    const response = await route.fetch();
    const jobs = (await response.json()) as JobsResponse;
    const { run, ...last } = jobs.last;
    const current = { state: "running", jobId: run, kind: "run", verb: "uninstall", cancellable: false };
    await route.fulfill({ response, json: held && run && !jobs.current ? { ...jobs, current, last } : jobs });
  });
  return release;
}

test.describe("component-first library", () => {
  test.use({ setup: { files: vendored({
    "upstream/src-a/skills/delta/SKILL.md": "---\nname: delta\ndescription: another shared skill\n---\n",
    "install.yml": "runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: [gamma]\n  opencode:\n    skills: [gamma]\n  pi:\n    skills: [gamma]\n",
  }) } });

  test("two components, five destinations and one approval per component", async ({ page }) => {
    await expect(waits(page, "Components")).toHaveText("2 need review");
    await page.getByLabel("Show", { exact: true }).selectOption("review");
    await expect(rows(page)).toHaveCount(2);
    await page.getByLabel("Runtime", { exact: true }).selectOption("codex");
    await expect(rows(page)).toHaveCount(1);
    // a filter narrows the list, never the work
    await expect(waits(page, "Components")).toHaveText("2 need review");
    await row(page, "skills/src-a/gamma").getByRole("link", { name: "Review" }).click();
    const r = page.getByTestId("review");
    await expect(r).toContainText("Goes to claude, codex, opencode and pi.");
    await approve(page, "src-a/gamma");
    await expect(waits(page, "Components")).toHaveText("1 needs review");
    await expect(r).toContainText("src-a/delta");
    await expect(r).toContainText("Goes to claude.");
    await approve(page, "src-a/delta");
    await expect(waits(page, "Components")).toHaveCount(0);
    await go(page, "Components");
    await expect(page.getByLabel("Runtime", { exact: true })).toHaveValue("codex");
    await go(page, "Runtimes");
    await expect(page.locator("main")).not.toContainText(/\breview/i);
  });
});

test.describe("staged source", () => {
  test.use({ setup: {
    files: vendored(),
    vendir: [
      "set -eu",
      "sed -i 's/sha: aaaa/sha: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/' dotcrate.lock",
      "mkdir -p upstream/src-a/skills/gamma",
      "printf '%s\\n' '---' 'name: gamma' 'description: gamma skill for tests' '---' 'new version' > upstream/src-a/skills/gamma/SKILL.md",
    ].join("\n"),
  } });

  test("a comparison with the files in the config says what it can leave out, and holds nothing up", async ({ page }) => {
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    const r = page.getByTestId("review");
    const said = "This can leave out lines you never approved.";
    await expect(r).not.toContainText(said);
    await page.getByLabel("Compare with the files in your config instead").check();
    await expect(r).toContainText(said);
    await markReviewed(page, "gamma");
  });

  test("a change whose files moved on is loaded again before it can be marked", async ({ page }) => {
    await page.route("**/api/reviews/*/mark-reviewed", (route) => route.fulfill({ status: 409, json: { code: "digest_changed", message: "src-a/gamma: files changed", revision: 0 } }), { times: 1 });
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    await expect(page.getByTestId("review")).toContainText("new version");
    const again = page.waitForRequest("**/api/updates/*/review", { timeout: 3000 });
    await dock(page).getByRole("button", { name: "Mark reviewed" }).click();
    await expect(notice(page)).toContainText("Mark reviewed failed: src-a/gamma: files changed");
    await again;
    await markReviewed(page, "gamma");
  });

  test("a double click on Mark reviewed marks once and reports no error", async ({ page }) => {
    const sent = await slowly(page, "mark-reviewed");
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    await dock(page).getByRole("button", { name: "Mark reviewed" }).dblclick();
    await expect(page.getByTestId("changed")).toContainText(", reviewed");
    await page.waitForTimeout(500);
    expect(sent).toHaveLength(1);
    await expect(page.getByRole("alert")).toHaveCount(0);
  });

  test("a review that could not be loaded says so and loads on request", async ({ page }) => {
    await check(page);
    await page.route("**/api/updates/*/review", (route) => route.fulfill({ status: 500, json: { code: "internal", message: "out of reach", revision: 0 } }), { times: 1 });
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    await expect(notice(page)).toContainText("Load the review failed: out of reach");
    await expect(page.getByText("The review could not be loaded.")).toBeVisible();
    await expect(dock(page).getByRole("button", { name: "Mark reviewed" })).toHaveCount(0);
    await page.getByRole("button", { name: "Load it again" }).click();
    await expect(page.getByTestId("review")).toContainText("new version");
  });

  test("an update that ends on another screen leaves the reader there", async ({ page, dotcrate }) => {
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    await markReviewed(page, "gamma");
    const letGo = await holdJob(page);
    await apply(page).click();
    await go(page, "Install");
    letGo();
    await expect(notice(page)).toContainText("Source updated.");
    await page.waitForTimeout(200);
    await expect(page.getByRole("heading", { level: 1, name: "Install" })).toBeVisible();
    expect(dotcrate.read("dotcrate.lock")).toContain("bbbb");
  });

  test("review and discard have no effect on disk, apply precedes install", async ({ page, dotcrate }) => {
    await approveOnly(page, "src-a/gamma");
    const original = ["dotcrate.lock", "dotcrate.vetted", gamma + "/SKILL.md"].map(path => [path, dotcrate.read(path)] as const);
    const unchanged = () => {
      for (const [path, contents] of original) expect(dotcrate.read(path)).toBe(contents);
    };
    const installed = join(dotcrate.home, ".claude/skills/gamma/SKILL.md");
    const link = source(page, "src-a").getByRole("link", { name: "Review update" });
    // Discard on Sources drops the staged update without opening it.
    await check(page);
    await expect(link).toBeVisible();
    await source(page, "src-a").getByRole("button", { name: "Discard" }).click();
    await expect(link).toHaveCount(0);
    unchanged();

    for (const discard of [true, false]) {
      await check(page);
      await expect(link).toBeVisible();
      await go(page, "Components");
      await row(page, "skills/src-a/gamma").getByRole("link", { name: "Review update" }).click();
      await expect(apply(page)).toBeDisabled();
      await expect(page.getByTestId("review")).toContainText("new version");
      await markReviewed(page, "gamma");
      await expect(apply(page)).toBeEnabled();
      unchanged();
      if (discard) {
        await page.getByRole("button", { name: "Discard" }).click();
        await expect(page.getByRole("heading", { level: 1, name: "Sources" })).toBeVisible();
        unchanged();
      } else {
        await apply(page).click();
        await expect(notice(page)).toContainText("Source updated. Your runtimes are unchanged.");
      }
    }
    expect(dotcrate.read("dotcrate.lock")).toContain("bbbb");
    expect(dotcrate.read(gamma + "/SKILL.md")).toContain("new version");
    expect(existsSync(installed)).toBe(false);
    await install(page);
    expect(readFileSync(installed, "utf8")).toContain("new version");
    await expect(page.getByRole("heading", { name: "Nothing to install" })).toBeVisible();

    // Deselecting gamma marks its slot and previews the removal, with the text that goes.
    await go(page, "Components");
    await slot(page, "gamma", "claude").uncheck();
    await expect(slot(page, "gamma", "claude")).toHaveAttribute("title", "Comes out with the next install");
    await go(page, "Install");
    const gone = change(page, "claude", "gamma");
    await expect(gone).toContainText("Comes out");
    await gone.getByRole("button", { name: "Compare" }).click();
    await expect(gone.locator(".line", { hasText: "new version" })).toBeVisible();
  });
});

test.describe("one pin for multiple changes", () => {
  test.use({ setup: {
    files: vendored(),
    vendir: [
      "set -eu",
      "sed -i 's/sha: aaaa/sha: cccccccccccccccccccccccccccccccccccccccc/' dotcrate.lock",
      "for skill in gamma delta; do",
      '  mkdir -p "upstream/src-a/skills/$skill"',
      '  printf "%s\\n" "---" "name: $skill" "description: updated skill" "---" > "upstream/src-a/skills/$skill/SKILL.md"',
      "done",
    ].join("\n"),
  } });

  test("a proposed addition and a change require separate consent before one update", async ({ page, dotcrate }) => {
    await approveOnly(page, "src-a/gamma");
    await check(page);
    await go(page, "Components");
    await page.getByLabel("Show", { exact: true }).selectOption("update");
    await expect(rows(page)).toHaveCount(1);
    const offer = page.locator('tr[data-offer="skills/src-a/delta"]');
    await expect(offer).toContainText("New skill, not in your config yet");
    await offer.getByRole("link", { name: "Review update" }).click();
    await markReviewed(page, "delta");
    // the change is next, and the source waits for it
    await expect(apply(page)).toBeDisabled();
    await markReviewed(page, "gamma");
    await expect(apply(page)).toBeEnabled();
    expect(dotcrate.read("dotcrate.lock")).toContain("aaaa");
    await go(page, "Components");
    const reviewed = page.getByRole("link", { name: "Reviewed", exact: true });
    await expect(reviewed).toHaveCount(2);
    await reviewed.first().click();
    await apply(page).click();
    await expect(notice(page)).toContainText("Source updated.");
    expect(dotcrate.read("dotcrate.lock")).toContain("cccc");
    await expect(dock(page).getByRole("link", { name: "Preview install" })).toBeVisible();
  });
});

test.describe("an update of three components", () => {
  test.use({ setup: {
    files: vendored(),
    vendir: [
      "set -eu",
      "sed -i 's/sha: aaaa/sha: cccccccccccccccccccccccccccccccccccccccc/' dotcrate.lock",
      "for skill in gamma delta epsilon; do",
      '  mkdir -p "upstream/src-a/skills/$skill"',
      '  printf "%s\\n" "---" "name: $skill" "description: updated skill" "---" > "upstream/src-a/skills/$skill/SKILL.md"',
      "done",
    ].join("\n"),
  } });

  test("an answer about one leaves alone the one opened meanwhile", async ({ page }) => {
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    const review = page.getByTestId("review").getByRole("heading", { level: 2 });
    const open = (name: string) => page.getByRole("navigation", { name: "Components in this update" }).getByRole("link", { name: new RegExp(`^${name}`) }).click();
    await expect(review).toHaveText(/delta$/);

    await slowly(page, "mark-reviewed");
    await dock(page).getByRole("button", { name: "Mark reviewed" }).click();
    await open("gamma");
    await expect(page.getByTestId("changed").filter({ hasText: "delta" })).toContainText(", reviewed");
    await page.waitForTimeout(200);
    await expect(review).toHaveText(/gamma$/);

    // a review that fails to load is not the failure of the next one, which still loads
    let answers = 0;
    await page.route("**/api/updates/*/review", async (route) => {
      await new Promise((r) => setTimeout(r, 300));
      if (answers++) return new Promise(() => undefined);
      return route.fulfill({ status: 500, json: { code: "internal", message: "out of reach", revision: 0 } });
    });
    await open("epsilon");
    await open("delta");
    await expect(notice(page)).toContainText("Load the review failed: out of reach");
    await expect(page.getByText("Loading the review…")).toBeVisible();
  });
});

test.describe("selection and review", () => {
  test.use({ setup: { files: vendored({ "install.yml": "runtimes:\n  claude:\n    skills: [alpha]\n" }) } });

  test("selecting the first destination adds one review and clearing the last removes it", async ({ page }) => {
    const preview = dock(page).getByRole("link", { name: "Preview install" });
    await expect(preview).toBeVisible();
    const box = slot(page, "gamma", "claude");
    await box.check();
    await expect(dock(page).getByRole("link", { name: "Review 1" })).toBeVisible();
    await expect(row(page, "skills/src-a/gamma").getByRole("link", { name: "Review" })).toBeVisible();
    await box.uncheck();
    await expect(preview).toBeVisible();
    await expect(waits(page, "Components")).toHaveCount(0);
  });
});

test.describe("conflicting addition", () => {
  test.use({ setup: {
    files: vendored(),
    vendir: [
      "set -eu",
      "sed -i 's/sha: aaaa/sha: dddddddddddddddddddddddddddddddddddddddd/' dotcrate.lock",
      "mkdir -p upstream/src-a/skills/alpha upstream/src-a/skills/gamma",
      "printf '%s\\n' '---' 'name: alpha' 'description: proposed skill' '---' > upstream/src-a/skills/alpha/SKILL.md",
      "printf '%s\\n' '---' 'name: gamma' 'description: gamma skill for tests' '---' '' '# Gamma' 'line two' > upstream/src-a/skills/gamma/SKILL.md",
    ].join("\n"),
  } });

  test("reviewing an addition cannot override an installed name collision", async ({ page, dotcrate }) => {
    await approveOnly(page, "src-a/gamma");
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    await expect(page.getByTestId("changed")).toContainText("New skill, needs review");
    await markReviewed(page, "alpha");
    await expect(page.locator("main")).toContainText("name collision");
    await expect(page.locator("main")).toContainText("own/alpha");
    await expect(page.getByRole("link", { name: "Rename one of them" })).toHaveAttribute("href", "#components");
    await expect(dock(page)).toContainText("Something in your config stands in the way.");
    await expect(apply(page)).toBeDisabled();
    expect(dotcrate.read("dotcrate.lock")).toContain("aaaa");
  });
});

test.describe("removed component blockers", () => {
  test.use({ setup: {
    files: vendored({
      "install.yml": "runtimes:\n  claude:\n    skills:\n      all: true\n      exclude: [gamma-renamed]\noverrides:\n  src-a/gamma: gamma-renamed\n",
    }),
    vendir: [
      "set -eu",
      "sed -i 's/sha: aaaa/sha: eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee/' dotcrate.lock",
      "mkdir -p upstream/src-a/skills",
    ].join("\n"),
  } });

  test("override and exclude blockers link to Components", async ({ page }) => {
    await check(page);
    await source(page, "src-a").getByRole("link", { name: "Review update" }).click();
    await expect(page.locator("main")).toContainText("overrides it");
    await expect(page.locator("main")).toContainText("exclude list names it");
    await expect(page.getByRole("link", { name: "Change the installed name" })).toHaveAttribute("href", "#components");
    await expect(page.getByRole("link", { name: "Change the selection" })).toHaveAttribute("href", "#components");
    await expect(apply(page)).toBeDisabled();
  });
});
