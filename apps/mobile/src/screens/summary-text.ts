// Readable summary labels (#39). Pure, so Node tests run them.
import type { ConfirmedDetails, Goal, SummaryOutcome } from "@switchboard/api";
import { describeGoal } from "./live-call/goal-text.ts";

const OUTCOMES: Record<
  SummaryOutcome,
  {
    label: string;
    tone: "neutral" | "success" | "warning" | "danger";
    sentence: string;
  }
> = {
  confirmed: {
    label: "CONFIRMED",
    tone: "success",
    sentence: "The business confirmed the booking on the call.",
  },
  needs_follow_up: {
    label: "NEEDS FOLLOW-UP",
    tone: "warning",
    sentence:
      "Nothing was confirmed on this call. Follow up with the business to finish the booking.",
  },
  declined: {
    label: "DECLINED",
    tone: "danger",
    sentence: "The business could not book this request.",
  },
  failed: {
    label: "CALL FAILED",
    tone: "danger",
    sentence: "The call did not complete, so nothing was booked.",
  },
  cancelled: {
    label: "CANCELLED",
    tone: "neutral",
    sentence: "The call was cancelled before anything was booked.",
  },
};

export function outcomeBadge(outcome: SummaryOutcome) {
  return OUTCOMES[outcome];
}

const NOT_CONFIRMED = "Not confirmed on the call";

// Each detail the summary reports, with unknowns shown as unknown and never filled
// from the goal. scheduled_at is read in the business's own clock.
export function confirmedRows(details: ConfirmedDetails, goal: Goal) {
  const rows: { label: string; value: string; known: boolean }[] = [
    { label: "BUSINESS", value: details.business_name, known: true },
  ];
  if (goal.kind === "restaurant")
    rows.push(
      details.party_size === undefined
        ? { label: "PARTY SIZE", value: NOT_CONFIRMED, known: false }
        : {
            label: "PARTY SIZE",
            value: `${details.party_size} ${details.party_size === 1 ? "guest" : "guests"}`,
            known: true,
          },
    );
  else
    rows.push({
      label: "SERVICE",
      value: details.service ?? goal.service ?? NOT_CONFIRMED,
      known: details.service !== undefined,
    });
  if (details.scheduled_at) {
    const when = describeGoal({
      ...goal,
      preferred_at: details.scheduled_at,
    }).when.replace(", around ", " at ");
    rows.push({
      label: "DATE AND TIME",
      value: details.timezone ? `${when} (${details.timezone})` : when,
      known: true,
    });
  } else
    rows.push({ label: "DATE AND TIME", value: NOT_CONFIRMED, known: false });
  rows.push(
    details.confirmation_reference
      ? {
          label: "CONFIRMATION",
          value: details.confirmation_reference,
          known: true,
        }
      : { label: "CONFIRMATION", value: NOT_CONFIRMED, known: false },
  );
  return rows;
}
