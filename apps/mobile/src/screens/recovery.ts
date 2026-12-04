// Failure messaging (#49): every provider, network or stale-state error maps to a
// plain explanation and the one action that helps. Pure, so Node tests run it.
import type { ProviderError } from "@switchboard/api";

export type RecoveryAction =
  | "retry"
  | "calls"
  | "review"
  | "open_call"
  | "new_call"
  | "summary";

export type Recovery = {
  title: string;
  message: string;
  actions: readonly RecoveryAction[];
};

// A provider.error event on a call. Codes are the server's stable, user-safe codes.
export function providerRecovery(
  error: ProviderError,
  callFailed: boolean,
): Recovery {
  const after = callFailed
    ? (["new_call", "summary"] as const)
    : (["summary"] as const);
  switch (error.code) {
    case "call_busy":
      return {
        title: "The line was busy",
        message:
          "The business's line was busy, so nothing was booked. Try again in a few minutes.",
        actions: after,
      };
    case "call_no_answer":
      return {
        title: "No one answered",
        message:
          "The business did not pick up, so nothing was booked. They may be closed; try again during opening hours.",
        actions: after,
      };
    case "dial_timeout":
      return {
        title: "The call never connected",
        message:
          "The phone service did not connect the call in time. It was hung up and will not be redialed automatically.",
        actions: after,
      };
    case "media_disconnected":
      return {
        title: "The call dropped",
        message:
          "The audio connection was lost and the call was hung up. Everything said before the drop is kept below; nothing else was booked.",
        actions: after,
      };
    case "call_failed":
      return {
        title: "The call failed",
        message:
          "The phone service could not complete the call, so nothing was booked.",
        actions: after,
      };
    default:
      return {
        title: callFailed ? "The call failed" : "A service had a problem",
        message: callFailed
          ? `The ${providerName(error.provider)} stopped working, so the call ended and nothing more was booked.`
          : `The ${providerName(error.provider)} had a problem.${error.retryable ? " Switchboard is retrying." : ""}`,
        actions: after,
      };
  }
}

function providerName(provider: ProviderError["provider"]) {
  return {
    telephony: "phone service",
    stt: "transcription service",
    llm: "reply assistant",
    tts: "voice service",
  }[provider];
}

// A failed request to our API while starting a call.
export function startRecovery(code: string): Recovery {
  switch (code) {
    case "conflict":
      return {
        title: "Already started",
        message:
          "This call was already started, so it will not be dialed again. Open the call to follow it.",
        actions: ["open_call"],
      };
    case "provider_unavailable":
      return {
        title: "Start not confirmed",
        message:
          "Switchboard could not confirm the call started. It will not be retried automatically. Check your calls before trying a new one.",
        actions: ["calls"],
      };
    case "unauthenticated":
      return {
        title: "Session expired",
        message:
          "Your session expired. Return to the review screen to save the goal again.",
        actions: ["review"],
      };
    case "rate_limited":
      return {
        title: "Too many requests",
        message: "Wait a moment, then try starting the call again.",
        actions: ["retry"],
      };
    case "invalid_argument":
      return {
        title: "Cannot start this call",
        message:
          "These call settings cannot be started. Real calls need server approval and an allowed number.",
        actions: ["review"],
      };
    default:
      return {
        title: "Start failed",
        message: "The call could not be started. Try again.",
        actions: ["retry"],
      };
  }
}
