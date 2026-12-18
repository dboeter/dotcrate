import { execFileSync } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

// Builds dotcrate-ui from the tree, with the dist/ the build just wrote,
// and dotcrate for the flows that change the config from a terminal.
export default function globalSetup(): void {
  const dir = mkdtempSync(join(tmpdir(), "dotcrate-ui-e2e-"));
  const build = (name: string) => {
    const bin = join(dir, process.platform === "win32" ? `${name}.exe` : name);
    execFileSync("go", ["build", "-o", bin, `./cmd/${name}`], { cwd: resolve(import.meta.dirname, "../.."), stdio: "inherit" });
    return bin;
  };
  process.env.DOTCRATE_UI_BIN = build("dotcrate-ui");
  process.env.DOTCRATE_BIN = build("dotcrate");
}
