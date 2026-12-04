// Call history (#33): GET /v1/calls, newest first, with an opaque cursor.
import { CallRequestError, getResource } from "./calls.ts";
import {
  type CallPage,
  LIMITS,
  type ListCallsQuery,
  parseCall,
  parseListCallsQuery,
} from "./types.ts";

export function parseCallPage(value: unknown): CallPage {
  if (typeof value !== "object" || value === null || Array.isArray(value))
    throw new Error("page");
  const v = value as Record<string, unknown>;
  for (const key of Object.keys(v))
    if (key !== "calls" && key !== "next_cursor") throw new Error(key);
  if (!Array.isArray(v.calls) || v.calls.length > LIMITS.listMax)
    throw new Error("calls");
  const next = v.next_cursor;
  if (
    next !== null &&
    (typeof next !== "string" ||
      next.length === 0 ||
      next.length > LIMITS.cursor)
  )
    throw new Error("next_cursor");
  return { calls: v.calls.map(parseCall), next_cursor: next };
}

export async function listCalls(
  baseUrl: string,
  query: ListCallsQuery = {},
  signal?: AbortSignal,
): Promise<CallPage> {
  const q = parseListCallsQuery(query);
  const params = new URLSearchParams();
  if (q.cursor !== undefined) params.set("cursor", q.cursor);
  if (q.limit !== undefined) params.set("limit", String(q.limit));
  const search = params.toString();
  const data = await getResource(
    baseUrl,
    `/v1/calls${search ? `?${search}` : ""}`,
    signal,
  );
  try {
    return parseCallPage(data);
  } catch {
    throw new CallRequestError("internal", 500);
  }
}
