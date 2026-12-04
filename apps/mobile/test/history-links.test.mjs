import assert from "node:assert/strict";
import { test } from "node:test";
import {
  historyAction,
  modeBadge,
  savedLabel,
} from "../src/screens/history-links.ts";

const id = "00000000-0000-4000-8000-000000000010";

test("drafts open the draft, active calls resume, finished calls open the summary", () => {
  assert.deepEqual(historyAction({ id, status: "draft" }), {
    label: "Open draft",
    href: `/calls/${id}`,
  });
  for (const status of ["dialing", "connected", "paused"])
    assert.deepEqual(historyAction({ id, status }), {
      label: "Return to call",
      href: `/calls/${id}?live=1`,
    });
  for (const status of ["ended", "failed", "cancelled"])
    assert.deepEqual(historyAction({ id, status }), {
      label: "View summary",
      href: `/calls/${id}/summary`,
    });
});

test("mock and real calls are always labelled", () => {
  assert.equal(modeBadge("mock").label, "MOCK CALL");
  assert.equal(modeBadge("real").label, "REAL CALL");
});

test("saved dates omit the year only for this year", () => {
  const now = new Date(2026, 11, 20);
  assert.equal(
    savedLabel(new Date(2026, 11, 4, 12).toISOString(), now),
    "Saved Dec 4",
  );
  assert.equal(
    savedLabel(new Date(2025, 0, 2, 12).toISOString(), now),
    "Saved Jan 2, 2025",
  );
  assert.equal(savedLabel("nope", now), "");
});
