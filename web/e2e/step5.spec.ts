import { createHash } from "node:crypto";
import { existsSync, readFileSync, symlinkSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import type { JobsResponse } from "../src/api/types";
import { expect, test, type DotCrate } from "./dotcrate";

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

async function nav(page: Page, name: string): Promise<void> {
  await page.locator("nav.nav a", { hasText: name }).click();
}

/** Opens the component review and returns the card for gamma. */
async function review(page: Page) {
  await nav(page, "Components");
  await page.getByRole("button", { name: /^Review( refusal)?$/ }).click();
  const r = page.getByTestId("review").filter({ hasText: "src-a/gamma" });
  await expect(r).toBeVisible();
  return r;
}

async function approve(page: Page): Promise<void> {
  const r = await review(page);
  await r.getByRole("button", { name: "Approve src-a/gamma" }).click();
  await expect(r).toHaveCount(0);
  await page.keyboard.press("Escape");
}

async function openLastReport(page: Page): Promise<void> {
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Last run report" }).click();
}

const sha256 = (data: string | Uint8Array) => createHash("sha256").update(data).digest("hex");

test.describe("review", () => {
  test.use({ setup: { files: vendored() } });

  test("review auto-loads and approves a vendored component, then installs", async ({ page, dotcrate }) => {
    await nav(page, "Files");
    await expect(page.getByRole("link", { name: "Open review" })).toBeVisible();

    const r = await review(page);
    await expect(r).toContainText("No previous approval — every file is shown.");
    await page.getByRole("button", { name: "Expand all" }).click();
    await expect(r.locator(".line.add", { hasText: "line two" })).toBeVisible();
    await expect(r).toContainText("SHA-256");

    await r.getByRole("button", { name: "Approve src-a/gamma" }).click();
    await expect(r).toHaveCount(0);
    await expect(page.getByTestId("notice")).toContainText("Approved src-a/gamma.");
    await expect(page.getByText("Component approved.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Re-check" })).toBeDisabled();

    // Install directly from the completion CTA.
    await page.getByRole("dialog").getByRole("button", { name: "Preview install" }).click();
    await page.getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");
    expect(existsSync(join(dotcrate.home, ".claude/skills/gamma/SKILL.md"))).toBe(true);
  });

  test("Review component from the Components inspector opens Review without errors or busy races", async ({ page }) => {
    await page.getByRole("button", { name: "gamma", exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Review component" }).click();
    await expect(page.getByRole("dialog", { name: "Review" })).toBeVisible();
    await expect(page.getByTestId("review").filter({ hasText: "src-a/gamma" })).toBeVisible();
    await expect(page.getByRole("alert")).toHaveCount(0);
  });

  test("an approval after the files changed is refused", async ({ page, dotcrate }) => {
    const r = await review(page);
    dotcrate.write(`${gamma}/SKILL.md`, "---\nname: gamma\ndescription: changed behind the review\n---\n");
    await r.getByRole("button", { name: "Approve src-a/gamma" }).click();
    await expect(page.getByTestId("notice")).toContainText("changed");
    await expect(page.getByTestId("notice")).toContainText(/^Approve src-a\/gamma failed: /);
    await expect(page.getByRole("alert")).toContainText("changed");
    await expect(r.getByRole("button", { name: "Approve src-a/gamma" })).toBeVisible();
  });

  test("a component that can never be approved can still be reviewed to read the refusal", async ({ page, dotcrate }) => {
    symlinkSync("SKILL.md", join(dotcrate.config, gamma, "link.md"));
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(page.getByTestId("notice")).toContainText("Reloaded config.");
    const r = await review(page);
    await expect(r).toContainText("Cannot be approved");
  });

  test("every diff starts collapsed; expand or collapse one file or all", async ({ page }) => {
    const r = await review(page);
    const skill = r.locator(".file", { hasText: "SKILL.md" });
    const line = skill.locator(".line.add", { hasText: "line two" });
    const toggle = skill.getByRole("button", { name: "SKILL.md" });
    await expect(line).toBeHidden();
    await expect(skill.locator(".name")).toBeVisible();
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await toggle.click();
    await expect(line).toBeVisible();
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    await page.getByRole("button", { name: "Collapse all" }).click();
    await expect(line).toBeHidden();
    await page.getByRole("button", { name: "Expand all" }).click();
    await expect(line).toBeVisible();
  });
});

test.describe("binary", () => {
  const logo = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x00, 0x01, 0x02, 0xff]);
  test.use({ setup: { files: vendored({ [`${gamma}/logo.bin`]: logo }) } });

  test("a binary file shows its size and SHA-256", async ({ page }) => {
    const r = await review(page);
    const file = r.locator(".file", { hasText: "logo.bin" });
    await expect(file).toContainText(`new: ${logo.length} bytes, SHA-256 ${sha256(logo)}`);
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
    await approve(page);
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await page.getByRole("button", { name: "Review update" }).click();

    let d = page.getByRole("dialog", { name: "Update source" });
    await expect(d).toContainText("current files (approved)");
    await d.getByRole("button", { name: "SKILL.md" }).click();
    await d.getByRole("button", { name: "notes.txt" }).click();
    const skill = d.locator(".file", { hasText: "SKILL.md" });
    await expect(skill.locator(".line.del", { hasText: "line two" })).toBeVisible();
    await expect(skill.locator(".line.add", { hasText: "line two" })).toBeVisible();
    await expect(skill.locator(".line.add .eol").first()).toBeVisible();
    await expect(skill.locator(".line.del .eol")).toHaveCount(0);
    const notes = d.locator(".file", { hasText: "notes.txt" });
    await expect(notes.locator(".line.del", { hasText: "text first" })).toBeVisible();
    const bin = new Uint8Array([0x62, 0x69, 0x6e, 0x00, 0x61, 0x72, 0x79]);
    await expect(notes).toContainText(`new: ${bin.length} bytes, SHA-256 ${sha256(bin)}`);
    await d.getByRole("button", { name: "Mark reviewed" }).click();
    await d.getByRole("button", { name: "Update source" }).click();
    await expect(d).toHaveCount(0);

    await nav(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await page.getByRole("button", { name: "Review update" }).click();
    d = page.getByRole("dialog", { name: "Update source" });
    await d.getByRole("button", { name: "notes.txt" }).click();
    const back = d.locator(".file", { hasText: "notes.txt" });
    await expect(back).toContainText(`old: ${bin.length} bytes, SHA-256 ${sha256(bin)}`);
    await expect(back.locator(".line.add", { hasText: "text again" })).toBeVisible();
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
        'for p in $picks; do mkdir -p "upstream/acme/$(dirname "$p")"; cp -r "$REMOTE_DIR/$p" "upstream/acme/$p"; done',
      ].join("\n"),
    },
  });

  test("browse a local repository and add from it inline on Sources", async ({ page, dotcrate }) => {
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Add repository" }).click();
    await page.getByLabel("Git URL").fill(dotcrate.remote);
    await page.getByRole("button", { name: "Browse" }).click();
    await expect(page.getByText("a skill from the remote")).toBeVisible();
    await page.getByRole("checkbox", { name: "pick skills/b" }).check();
    await page.getByLabel("Source name").fill("acme");
    // Plan previews automatically with per-path lines, and the add panel can be closed or submitted.
    await expect(page.getByTestId("plan")).toContainText("skills/b");
    await expect(page.getByTestId("plan")).toContainText("creates acme");
    await page.getByRole("button", { name: "Close add panel" }).click();
    await expect(page.getByRole("heading", { name: "Add from a repository" })).toHaveCount(0);
    await page.getByRole("button", { name: "Add repository" }).click();
    await page.getByRole("button", { name: "Add 1 component" }).click();
    await expect(page.getByTestId("report")).toContainText("add");
    await expect(page.getByTestId("report")).toContainText("done");
    await page.getByRole("button", { name: "Dismiss add report" }).click();
    await expect(page.getByTestId("report")).toHaveCount(0);
    expect(dotcrate.read("sources.yml")).toContain("acme");

    // Reloading drops the browse result.
    await page.reload();
    await nav(page, "Sources");
    await expect(page.getByText("a skill from the remote")).toHaveCount(0);
    await expect(page.getByRole("cell", { name: /acme/ }).first()).toBeVisible();

    await nav(page, "Components");
    await expect(page.getByRole("button", { name: "b", exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "a", exact: true })).toHaveCount(0);
    expect(existsSync(join(dotcrate.config, "upstream/acme/skills/b/SKILL.md"))).toBe(true);
    expect(existsSync(join(dotcrate.config, "upstream/acme/skills/a"))).toBe(false);
  });
});

test.describe("cancel", () => {
  // Ctrl-C reaches the whole terminal group. Let dotcrate-ui cancel the child
  // so sleep cannot exit on SIGINT before the server sees the signal.
  test.use({ setup: { files: vendored(), vendir: "trap '' INT; touch $HOME/vendir-ready; exec sleep 600" } });

  test("cancel a running update check with the banner button", async ({ page }) => {
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await expect(page.getByTestId("phase")).toHaveText("src-a");
    await page.getByTestId("job").getByRole("button", { name: "Cancel" }).click();
    await expect(page.getByTestId("job")).toHaveCount(0);
    await expect(page.getByTestId("notice")).toContainText("canceled");
  });

  test("cancel a running update check with Ctrl-C", async ({ page, dotcrate }) => {
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await expect(page.getByTestId("job")).toContainText("Checking for updates");
    await expect.poll(() => existsSync(join(dotcrate.home, "vendir-ready"))).toBe(true);
    const before = dotcrate.output.length;
    dotcrate.ctrlC();
    await dotcrate.waitFor(/cancelling updates; dotcrate-ui keeps running/, before);
    await expect(page.getByTestId("job")).toHaveCount(0);
    await expect(page.getByTestId("notice")).toContainText("canceled");
    expect(dotcrate.running).toBe(true);
  });

  test("a page reloaded during an update check shows the job and its cancel", async ({ page }) => {
    await nav(page, "Sources");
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

  test("Check on a source row runs in place without navigating away", async ({ page, dotcrate }) => {
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Check src-a" }).click();
    await expect(page.getByTestId("notice")).toContainText("Your config is unchanged.");
    await expect(page.getByRole("heading", { name: "Sources", level: 1 })).toBeVisible();
    const args = readFileSync(join(dotcrate.home, "vendir-args"), "utf8");
    expect(args).toContain("-d upstream/src-a");
    expect(args).not.toContain("--locked");
  });

  test("changing a source ref prompts to check for updates", async ({ page }) => {
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Change", exact: true }).click();
    const field = page.getByRole("textbox", { name: "git ref of src-a" });
    await field.fill("v2");
    await page.getByRole("button", { name: "Set", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Ref for src-a set to v2. Check for updates to preview changes.");
    await expect(page.getByRole("button", { name: "Check src-a" }).first()).toBeVisible();
  });
});

test.describe("uninstall", () => {
  test("a page reloaded during an uninstall shows the job without a cancel", async ({ page, dotcrate }) => {
    await page.getByRole("button", { name: "Preview install" }).first().click();
    await page.getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");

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

    await openLastReport(page);
    await expect(page.getByTestId("report")).toContainText("uninstall");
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

export type { DotCrate };

test.describe("component-first library", () => {
  test.use({ setup: { files: vendored({
    "upstream/src-a/skills/delta/SKILL.md": "---\nname: delta\ndescription: another shared skill\n---\n",
    "install.yml": "runtimes:\n  claude:\n    skills: all\n  codex:\n    skills: [gamma]\n  opencode:\n    skills: [gamma]\n  pi:\n    skills: [gamma]\n",
  }) } });

  test("two components, five destinations and one approval per component", async ({ page }) => {
    await page.getByRole("link", { name: "Review (2)" }).click();
    const library = page.locator("ul.library");
    await expect(library.getByRole("listitem")).toHaveCount(2);
    await page.getByLabel("Destination", { exact: true }).selectOption("codex");
    await expect(library.getByRole("listitem")).toHaveCount(1);
    await expect(page.getByRole("link", { name: "Review (2)" })).toBeVisible();
    await library.getByRole("button", { name: "Review" }).click();
    const dialog = page.getByRole("dialog");
    for (const name of ["claude", "codex", "opencode", "pi"]) await expect(dialog).toContainText(name);
    await dialog.getByRole("button", { name: "Approve src-a/gamma" }).click();
    await expect(dialog).toContainText("Component approved.");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("link", { name: "Review (1)" })).toBeVisible();
    await expect(page.getByLabel("Destination", { exact: true })).toHaveValue("codex");
    await page.getByLabel("Destination", { exact: true }).selectOption("");
    await library.getByRole("button", { name: "Review" }).click();
    await dialog.getByRole("button", { name: "Approve src-a/delta" }).click();
    await expect(dialog).toContainText("Component approved.");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("link", { name: /^Review \(/ })).toHaveCount(0);
    await nav(page, "Runtimes");
    await expect(page.locator("main")).not.toContainText(/review/i);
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

  test("review and discard have no effect on disk, apply precedes install", async ({ page, dotcrate }) => {
    await approve(page);
    const original = ["dotcrate.lock", "dotcrate.vetted", gamma + "/SKILL.md"].map(path => [path, dotcrate.read(path)] as const);
    const installed = join(dotcrate.home, ".claude/skills/gamma/SKILL.md");
    // Direct discard on Sources drops the staged update without opening the panel.
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await expect(page.getByRole("button", { name: "Discard update" })).toBeVisible();
    await page.getByRole("button", { name: "Discard update" }).click();
    await expect(page.getByRole("button", { name: "Discard update" })).toHaveCount(0);
    for (const [path, contents] of original) expect(dotcrate.read(path)).toBe(contents);

    for (const discard of [true, false]) {
      await nav(page, "Sources");
      await page.getByRole("button", { name: "Check for updates" }).click();
      await expect(page.getByRole("button", { name: "View changes" })).toBeVisible();
      await nav(page, "Components");
      await page.getByRole("button", { name: "Review update" }).click();
      const dialog = page.getByRole("dialog");
      const apply = dialog.getByRole("button", { name: "Update source" });
      await expect(apply).toBeDisabled();
      await dialog.getByRole("button", { name: /SKILL.md/ }).click();
      await expect(dialog).toContainText("new version");
      await dialog.getByRole("button", { name: "Mark reviewed" }).click();
      await expect(apply).toBeEnabled();
      for (const [path, contents] of original) expect(dotcrate.read(path)).toBe(contents);
      if (discard) {
        await dialog.getByRole("button", { name: "Discard update" }).click();
        await expect(dialog).toHaveCount(0);
        for (const [path, contents] of original) expect(dotcrate.read(path)).toBe(contents);
      } else {
        await apply.click();
        await expect(dialog).toHaveCount(0);
      }
    }
    expect(dotcrate.read("dotcrate.lock")).toContain("bbbb");
    expect(dotcrate.read(gamma + "/SKILL.md")).toContain("new version");
    expect(existsSync(installed)).toBe(false);
    await page.getByRole("button", { name: "Preview install" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Install", exact: true }).click();
    await expect(page.getByTestId("notice")).toContainText("Installed.");
    expect(readFileSync(installed, "utf8")).toContain("new version");

    // Once installed, Preview install shows Up to date.
    await page.getByRole("button", { name: "Preview install" }).click();
    await expect(page.getByRole("dialog")).toContainText("Up to date");
    await page.keyboard.press("Escape");

    // Deselecting gamma makes its installed file STALE; Preview install lets you inspect the removal diff.
    await page.getByRole("button", { name: "gamma", exact: true }).click();
    await page.getByRole("dialog").getByRole("checkbox", { name: "claude" }).uncheck();
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Preview install" }).click();
    const preview = page.getByRole("dialog", { name: "Preview install" });
    await expect(preview).toContainText("Remove");
    await preview.locator(".entry", { hasText: "Remove" }).getByRole("button").click();
    await expect(page.getByRole("dialog", { name: "File changes" })).toBeVisible();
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
    await approve(page);
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await expect(page.getByRole("button", { name: "View changes" })).toBeVisible();
    await nav(page, "Components");
    await page.getByLabel("Updates", { exact: true }).check();
    const library = page.locator("ul.library");
    await expect(library.getByRole("listitem")).toHaveCount(2);
    await library.getByRole("listitem").filter({ hasText: "delta" }).getByRole("button", { name: "Review update" }).click();
    const dialog = page.getByRole("dialog");
    const mark = dialog.getByRole("button", { name: "Mark reviewed" });
    const apply = dialog.getByRole("button", { name: "Update source" });
    await mark.click();
    await expect(apply).toBeDisabled();
    await dialog.getByRole("button", { name: "Review next" }).click();
    await mark.click();
    await expect(apply).toBeEnabled();
    await page.keyboard.press("Escape");
    await expect(library.getByRole("button", { name: "Reviewed", exact: true })).toHaveCount(2);
    expect(dotcrate.read("dotcrate.lock")).toContain("aaaa");
    await library.getByRole("button", { name: "Reviewed", exact: true }).first().click();
    await apply.click();
    await expect(dialog).toHaveCount(0);
    expect(dotcrate.read("dotcrate.lock")).toContain("cccc");
    await expect(page.getByRole("button", { name: "Preview install" })).toBeVisible();
  });
});

test.describe("selection and review", () => {
  test.use({ setup: { files: vendored({ "install.yml": "runtimes:\n  claude:\n    skills: [alpha]\n" }) } });

  test("selecting the first destination adds one review and clearing the last removes it", async ({ page }) => {
    const preview = page.getByRole("button", { name: "Preview install" });
    await expect(preview).toBeVisible();
    await page.getByRole("button", { name: "gamma", exact: true }).click();
    const box = page.getByRole("dialog").getByRole("checkbox", { name: "claude" });
    await box.check();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("link", { name: "Review (1)" })).toBeVisible();
    await page.getByRole("button", { name: "gamma", exact: true }).click();
    await box.uncheck();
    await page.keyboard.press("Escape");
    await expect(preview).toBeVisible();
    await expect(page.getByRole("link", { name: "Review (1)" })).toHaveCount(0);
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
    await approve(page);
    await page.getByRole("button", { name: "Check for updates" }).click();
    await page.getByRole("listitem").filter({ hasText: "Proposed addition" }).getByRole("button", { name: "Review update" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "Mark reviewed" }).click();
    await expect(dialog).toContainText("name collision");
    await expect(dialog).toContainText("own/alpha");
    await expect(dialog.getByRole("link", { name: "Resolve in Components" })).toBeVisible();
    await expect(dialog.getByRole("button", { name: "Update source" })).toBeDisabled();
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
    await nav(page, "Sources");
    await page.getByRole("button", { name: "Check for updates" }).click();
    await page.getByRole("button", { name: "View changes" }).click();
    const dialog = page.getByRole("dialog", { name: "Update source" });
    await expect(dialog).toContainText("overrides it");
    await expect(dialog).toContainText("exclude list names it");
    await expect(dialog.getByRole("link", { name: "Edit override" })).toHaveAttribute("href", "#components");
    await expect(dialog.getByRole("link", { name: "Edit selection" })).toHaveAttribute("href", "#components");
    await expect(dialog.getByRole("button", { name: "Update source" })).toBeDisabled();
  });
});
