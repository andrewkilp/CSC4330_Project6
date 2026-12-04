import assert from "node:assert/strict";
import { test } from "node:test";
import { confirmedRows, outcomeBadge } from "../src/screens/summary-text.ts";

const goal = {
  kind: "restaurant",
  preferred_at: "2026-11-14T19:00:00-06:00",
  timezone: "America/Chicago",
  party_size: 4,
  constraints: [],
  contact_name: "Jordan Lee",
};

test("a confirmed reservation shows the business's details", () => {
  const rows = confirmedRows(
    {
      business_name: "Bayou Lantern Bistro",
      scheduled_at: "2026-11-14T20:45:00-06:00",
      timezone: "America/Chicago",
      party_size: 4,
      confirmation_reference: "BLB-2048",
    },
    goal,
  );
  assert.deepEqual(
    rows.map((r) => [r.label, r.value, r.known]),
    [
      ["BUSINESS", "Bayou Lantern Bistro", true],
      ["PARTY SIZE", "4 guests", true],
      ["DATE AND TIME", "Sat, Nov 14 at 8:45 PM (America/Chicago)", true],
      ["CONFIRMATION", "BLB-2048", true],
    ],
  );
});

test("unknown details stay unknown instead of copying the goal", () => {
  const rows = confirmedRows({ business_name: "Bistro" }, goal);
  for (const row of rows.slice(1)) {
    assert.equal(row.known, false);
    assert.equal(row.value, "Not confirmed on the call");
  }
});

test("every outcome has a label and an honest sentence", () => {
  for (const outcome of [
    "confirmed",
    "declined",
    "needs_follow_up",
    "failed",
    "cancelled",
  ]) {
    const badge = outcomeBadge(outcome);
    assert.ok(badge.label && badge.sentence);
  }
  assert.match(
    outcomeBadge("needs_follow_up").sentence,
    /Nothing was confirmed/,
  );
});
