import { expect, test } from "./dotcrate";
import { check, waits, type Section } from "./steps";

// Strings from components and the file system are shown whole (gui.md,
// Frontend). On a phone a long one may scroll inside its box; the page must
// never cut it off.

const screens = ["components", "sources", "runtimes", "review", "install", "install/checks", "install/files/claude", "add"];

test.use({
  setup: {
    files: {
      "upstream/src-a/skills/a-skill-whose-directory-name-is-far-wider-than-a-phone/SKILL.md":
        "---\nname: a-skill-whose-directory-name-is-far-wider-than-a-phone\ndescription: a skill for tests\n---\n",
      "sources.yml":
        "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: https://example.com/a, ref: v1}\n",
      "dotcrate.lock":
        "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {sha: aaaa}\n",
      "install.yml": "runtimes:\n  claude:\n    skills: all\n",
    },
    // an update, so that the section links are as wide as they get
    vendir: "set -eu\ncase \"$*\" in *--locked*) ;; *) sed -i 's/{sha: [a-z]*}/{sha: bbbb}/' dotcrate.lock ;; esac",
  },
});

test("on a phone no text is cut off or squeezed to nothing: what is wider than the screen scrolls", async ({ page }) => {
  await check(page);
  for (const s of ["Components", "Sources", "Install"] satisfies Section[]) await expect(waits(page, s)).toBeVisible();
  for (const width of [390, 320]) for (const s of screens) {
    await page.setViewportSize({ width, height: 844 });
    await page.evaluate((h) => (location.hash = `#${h}`), s);
    await expect(page.locator("main h1")).toBeVisible();
    if (s === "review") await expect(page.getByTestId("file")).toBeVisible();
    // the folded lists hold long names too
    await page.evaluate(() => document.querySelectorAll("main details").forEach((d) => ((d as HTMLDetailsElement).open = true)));
    const cut = await page.evaluate(() => {
      const app = document.querySelector(".app")!;
      const edge = document.documentElement.clientWidth;
      const bad: string[] = [];
      for (const e of app.querySelectorAll("*")) {
        if (e.children.length > 0 || !e.textContent?.trim()) continue;
        const r = e.getBoundingClientRect();
        if ((e as HTMLElement).offsetParent !== null && r.width < 1 && !e.closest(".visually-hidden")) {
          bad.push(`zero width: ${e.textContent.slice(0, 60)}`);
          continue;
        }
        if (r.right <= edge + 0.5) continue;
        let a = e.parentElement;
        let scrolls = false;
        while (a && a !== app) {
          const o = getComputedStyle(a).overflowX;
          if (o === "auto" || o === "scroll") {
            scrolls = true;
            break;
          }
          a = a.parentElement;
        }
        if (!scrolls) bad.push(e.textContent.slice(0, 60));
      }
      return bad;
    });
    expect(cut, `cut off on ${s} at ${width} px`).toEqual([]);
  }
});
