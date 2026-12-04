// Where each call in the history leads (#33; finished calls open the #39 summary). Pure, so Node tests run it.
import type { Call, CallStatus } from "@switchboard/api";

export type HistoryAction = { label: string; href: string };

const ACTIVE: readonly CallStatus[] = ["dialing", "connected", "paused"];

export function historyAction(
  call: Pick<Call, "id" | "status">,
): HistoryAction {
  const id = encodeURIComponent(call.id);
  if (call.status === "draft")
    return { label: "Open draft", href: `/calls/${id}` };
  if (ACTIVE.includes(call.status))
    return { label: "Return to call", href: `/calls/${id}?live=1` };
  return { label: "View summary", href: `/calls/${id}/summary` };
}

export function modeBadge(mode: Call["mode"]) {
  return mode === "real"
    ? { label: "REAL CALL", tone: "danger" as const }
    : { label: "MOCK CALL", tone: "warning" as const };
}

const MONTHS = "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec".split(" ");

// "Saved Dec 4" from the server's UTC created_at, in the viewer's own calendar.
export function savedLabel(createdAt: string, now = new Date()) {
  const d = new Date(createdAt);
  if (Number.isNaN(d.getTime())) return "";
  const day = `${MONTHS[d.getMonth()]} ${d.getDate()}`;
  return d.getFullYear() === now.getFullYear()
    ? `Saved ${day}`
    : `Saved ${day}, ${d.getFullYear()}`;
}
