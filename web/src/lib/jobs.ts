import type { JobInfo, Report, Verb } from "../api/types";

/** What a finished run is called in its report and notice. */
export const verbName: Record<Verb, string> = {
  "apply-update": "Update source",
  install: "Install",
  update: "Update",
  check: "Check",
  uninstall: "Uninstall",
};

const doing: Record<string, string> = {
  install: "Installing",
  update: "Updating sources",
  "apply-update": "Updating the source",
  check: "Running checks",
  uninstall: "Uninstalling",
  updates: "Checking for updates",
  browse: "Reading the repository",
  add: "Adding components",
  vet: "Loading the review",
};

/** Whether a report holds more than the error that came with it. */
export function tellsMore(r: Report | undefined): boolean {
  return !!r && !!(r.changes.length || r.findings.length || r.lines.length || r.unrecorded);
}

/** What a job is doing, for the dock. */
export function jobLabel(info: JobInfo | null): string {
  return doing[info?.verb || info?.kind || ""] ?? "Working";
}
