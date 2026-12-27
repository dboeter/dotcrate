import type { Client } from "../api/client";
import type { Ref, Source } from "../api/types";
import { act, say } from "./notice.svelte";
import { href, isOpen } from "./route";
import { plural } from "./session";

export async function checkUpdates(client: Client, source?: Source) {
  await act("Check for updates", async () => {
    const before = client.finished.updates;
    await client.checkUpdates(source?.name);
    const result = client.finished.updates;
    if (!result || before === result) return;
    if (result.error) {
      say(result.error.message, true);
      return;
    }
    const checked = client.state?.updates.filter(u => !source || u.source.ref === source.name.ref) ?? [];
    const failed = checked.filter(u => u.error).length;
    const available = checked.filter(u => u.result === "available" && !u.stale && !u.postponed).length;
    const postponed = checked.filter(u => u.postponed).length;
    const parts = [];
    if (failed) parts.push(`${plural(failed, "source check")} failed.`);
    if (available) parts.push(`${plural(available, "source update")} available. Your config is unchanged.`);
    if (postponed) parts.push(`${plural(postponed, "update")} still postponed.`);
    say(parts.join(" ") || "Sources are up to date.", failed > 0, isOpen("sources") ? null : { label: "See sources", run: () => { location.hash = href("sources"); } });
  });
}

/** Checks a postponed source again, and opens the review of its update. */
export function resumeUpdate(client: Client, source: Ref): Promise<void> {
  return stage(client, source, "Resume review", "The source could not be checked", "The source is up to date.", () => client.resumeUpdate(source));
}

/** Stages exactly a recorded revision, and opens its review. */
export function stageRevision(client: Client, source: Ref, id: string): Promise<void> {
  return stage(client, source, "Preview revision", "The revision could not be fetched", "The source is already at this revision.", () => client.stageRevision(source, id));
}

async function stage(client: Client, source: Ref, what: string, failed: string, same: string, start: () => Promise<void>): Promise<void> {
  const open = () => {
    location.hash = href("update", source.ref);
  };
  await act(what, async () => {
    const before = client.finished.updates;
    await start();
    const result = client.finished.updates;
    if (!result || before === result) return;
    const update = client.state?.updates.find(u => u.source.ref === source.ref);
    const problem = result.error?.message || update?.error;
    if (problem) say(`${failed}: ${problem}`, true);
    else if (update?.result !== "available") say(same);
    else if (isOpen("sources")) open();
    else say(`The review of ${source.label} is ready.`, false, { label: "Open the review", run: open });
  });
}
