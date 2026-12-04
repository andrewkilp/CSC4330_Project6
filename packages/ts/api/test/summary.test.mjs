import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { CallRequestError, getSummary } from "../src/index.ts";

const original = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = original;
});
const callId = "00000000-0000-4000-8000-000000000010";
const json = (body, status) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
const summary = {
  call_id: callId,
  outcome: "needs_follow_up",
  confirmed_details: {
    business_name: "Cypress Lane Salon",
    service: "Haircut",
  },
  evidence_turn_ids: ["00000000-0000-4000-8000-0000000000aa"],
  unresolved_questions: ["Can Sam call us back?"],
  next_steps: ["Follow up with Cypress Lane Salon."],
};

test("reads a summary and keeps unknown details absent", async () => {
  const urls = [];
  globalThis.fetch = async (url) => {
    urls.push(String(url));
    return json(summary, 200);
  };
  const got = await getSummary("http://api.test", callId);
  assert.equal(urls[0], `http://api.test/v1/calls/${callId}/summary`);
  assert.equal(got.outcome, "needs_follow_up");
  assert.equal(got.confirmed_details.scheduled_at, undefined);
  assert.equal(got.confirmed_details.confirmation_reference, undefined);
});

test("reports a live call as a status conflict", async () => {
  globalThis.fetch = async () =>
    json(
      {
        error: {
          code: "conflict",
          message: "The summary is available after the call ends.",
          field: "status",
        },
      },
      409,
    );
  await assert.rejects(
    getSummary("http://api.test", callId),
    (e) =>
      e instanceof CallRequestError &&
      e.code === "conflict" &&
      e.field === "status",
  );
});

test("rejects a summary for another call or an invalid outcome", async () => {
  globalThis.fetch = async () =>
    json({ ...summary, call_id: "00000000-0000-4000-8000-000000000011" }, 200);
  await assert.rejects(
    getSummary("http://api.test", callId),
    (e) => e instanceof CallRequestError && e.code === "internal",
  );
  globalThis.fetch = async () => json({ ...summary, outcome: "booked" }, 200);
  await assert.rejects(getSummary("http://api.test", callId));
  await assert.rejects(
    getSummary("http://api.test", "nope"),
    (e) => e instanceof CallRequestError && e.code === "not_found",
  );
});
