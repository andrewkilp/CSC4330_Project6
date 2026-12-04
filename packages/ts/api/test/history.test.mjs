import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { CallRequestError, listCalls, parseCallPage } from "../src/index.ts";

const original = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = original;
});
const call = (id, status = "ended") => ({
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
  status,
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
const a = "00000000-0000-4000-8000-000000000001";
const b = "00000000-0000-4000-8000-000000000002";

test("lists a page and passes the cursor and limit through", async () => {
  const urls = [];
  globalThis.fetch = async (url, init) => {
    urls.push(String(url));
    assert.equal(init.method, "GET");
    assert.equal(init.credentials, "include");
    return json(
      { calls: [call(a, "connected"), call(b)], next_cursor: "abc" },
      200,
    );
  };
  const page = await listCalls("http://api.test", { limit: 2, cursor: "xyz" });
  assert.equal(urls[0], "http://api.test/v1/calls?cursor=xyz&limit=2");
  assert.deepEqual(
    page.calls.map((c) => c.id),
    [a, b],
  );
  assert.equal(page.next_cursor, "abc");
  await listCalls("http://api.test");
  assert.equal(urls[1], "http://api.test/v1/calls");
});

test("an empty history has no next cursor", () => {
  assert.deepEqual(parseCallPage({ calls: [], next_cursor: null }), {
    calls: [],
    next_cursor: null,
  });
});

test("rejects malformed pages and bad queries", async () => {
  for (const bad of [
    { calls: [] },
    { calls: [], next_cursor: "" },
    { calls: [], next_cursor: "x".repeat(201) },
    { calls: [{}], next_cursor: null },
    { calls: [], next_cursor: null, extra: 1 },
  ])
    assert.throws(() => parseCallPage(bad));
  globalThis.fetch = async () => json({ calls: "no" }, 200);
  await assert.rejects(
    listCalls("http://api.test"),
    (e) => e instanceof CallRequestError && e.code === "internal",
  );
  await assert.rejects(listCalls("http://api.test", { limit: 0 }));
  await assert.rejects(listCalls("http://api.test", { limit: 101 }));
});

test("maps server errors to the contract codes", async () => {
  globalThis.fetch = async () =>
    json(
      {
        error: {
          code: "unauthenticated",
          message: "A valid session is required.",
        },
      },
      401,
    );
  await assert.rejects(
    listCalls("http://api.test"),
    (e) => e instanceof CallRequestError && e.code === "unauthenticated",
  );
  globalThis.fetch = async () => {
    throw new TypeError("network");
  };
  await assert.rejects(
    listCalls("http://api.test"),
    (e) => e instanceof CallRequestError && e.code === "provider_unavailable",
  );
});
