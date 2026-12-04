import assert from "node:assert/strict";
import { test } from "node:test";
import { providerRecovery, startRecovery } from "../src/screens/recovery.ts";

test("each telephony failure explains that nothing was booked and offers a way on", () => {
  for (const code of [
    "call_busy",
    "call_no_answer",
    "dial_timeout",
    "media_disconnected",
    "call_failed",
  ]) {
    const r = providerRecovery(
      { provider: "telephony", code, retryable: true },
      true,
    );
    assert.ok(r.title && r.message, code);
    assert.match(
      r.message,
      /nothing (else |more )?was booked|not be redialed/,
      code,
    );
    assert.deepEqual(r.actions, ["new_call", "summary"], code);
  }
});

test("unknown provider codes never echo the code or vendor text", () => {
  const r = providerRecovery(
    { provider: "tts", code: "vendor_quota_exceeded_x", retryable: true },
    false,
  );
  assert.doesNotMatch(r.message, /vendor_quota/);
  assert.match(r.message, /voice service/);
  assert.match(r.message, /retrying/);
});

test("start errors lead to the action that helps, never a silent redial", () => {
  assert.deepEqual(startRecovery("conflict").actions, ["open_call"]);
  assert.deepEqual(startRecovery("provider_unavailable").actions, ["calls"]);
  assert.match(startRecovery("provider_unavailable").message, /not be retried/);
  assert.deepEqual(startRecovery("unauthenticated").actions, ["review"]);
  assert.deepEqual(startRecovery("rate_limited").actions, ["retry"]);
  assert.deepEqual(startRecovery("internal").actions, ["retry"]);
});
