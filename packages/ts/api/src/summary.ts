// Post-call summary (#39): GET /v1/calls/{id}/summary, available once the call ends.
import { CallRequestError, getResource } from "./calls.ts";
import {
  createEventState,
  type EventState,
  hydrateSnapshot,
} from "./events.ts";
import { parseSummary, type Summary } from "./types.ts";

const UUID =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;

export async function getSummary(
  baseUrl: string,
  callId: string,
  signal?: AbortSignal,
): Promise<Summary> {
  if (!UUID.test(callId)) throw new CallRequestError("not_found", 404);
  const data = await getResource(
    baseUrl,
    `/v1/calls/${encodeURIComponent(callId)}/summary`,
    signal,
  );
  try {
    const summary = parseSummary(data);
    if (summary.call_id.toLowerCase() !== callId.toLowerCase())
      throw new Error("call");
    return summary;
  } catch {
    throw new CallRequestError("internal", 500);
  }
}

// The call's consistent snapshot (call, turns, responses) for read-only review.
export async function getCallRecord(
  baseUrl: string,
  callId: string,
  signal?: AbortSignal,
): Promise<EventState> {
  if (!UUID.test(callId)) throw new CallRequestError("not_found", 404);
  const data = await getResource(
    baseUrl,
    `/v1/calls/${encodeURIComponent(callId)}/snapshot`,
    signal,
  );
  try {
    return hydrateSnapshot(createEventState(callId), data);
  } catch {
    throw new CallRequestError("internal", 500);
  }
}
