import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { CallRequestError, startCall } from "../src/index.ts";

const original = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = original;
});
const callId = "00000000-0000-4000-8000-000000000010";
const key = "00000000-0000-4000-8000-000000000077";
const call = (id = callId) => ({
  id,
  owner_id: "00000000-0000-4000-8000-000000000020",
  mode: "mock",
  destination: "+12255550110",
  business_name: "Bistro (mock)",
  goal: {
    kind: "restaurant",
    preferred_at: "2026-11-20T19:00:00-06:00",
    timezone: "America/Chicago",
    party_size: 4,
    constraints: [],
    contact_name: "Jordan Lee",
  },
  status: "dialing",
  approval_mode: "always",
  context_revision: 0,
  created_at: "2026-11-13T12:00:00Z",
  updated_at: "2026-11-13T12:00:00Z",
});
const json = (body, status) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });

test("start posts only the idempotency key and returns the dialing call", async () => {
  const seen = [];
  globalThis.fetch = async (url, init) => {
    seen.push({ url: String(url), init });
    return json(call(), 200);
  };
  const started = await startCall("http://api.test", callId, key);
  assert.equal(started.status, "dialing");
  assert.equal(seen.length, 1);
  assert.equal(seen[0].url, `http://api.test/v1/calls/${callId}/start`);
  assert.equal(seen[0].init.method, "POST");
  assert.deepEqual(JSON.parse(seen[0].init.body), { idempotency_key: key });
});

test("start reports server errors and rejects a different call", async () => {
  globalThis.fetch = async () =>
    json(
      {
        error: {
          code: "conflict",
          message: "This call has already been started.",
          field: "status",
        },
      },
      409,
    );
  await assert.rejects(
    startCall("http://api.test", callId, key),
    (err) => err instanceof CallRequestError && err.code === "conflict",
  );
  globalThis.fetch = async () =>
    json(call("00000000-0000-4000-8000-000000000011"), 200);
  await assert.rejects(
    startCall("http://api.test", callId, key),
    (err) => err instanceof CallRequestError && err.code === "internal",
  );
});
