// Paged call history (#33): the session owner's calls, newest first, with mode and
// status badges and a link to resume or review each one.
import { type Call, CallRequestError, listCalls } from "@switchboard/api";
import { type Href, useFocusEffect, useRouter } from "expo-router";
import { useCallback, useRef, useState } from "react";
import { StyleSheet, View } from "react-native";
import { AppText, Badge, Button } from "../components";
import { theme as t } from "../theme";
import { historyAction, modeBadge, savedLabel } from "./history-links";
import {
  callTitle,
  describeGoal,
  kindLabel,
  statusBadge,
} from "./live-call/goal-text";

const API_URL = process.env.EXPO_PUBLIC_API_URL || "http://localhost:8080";
const PAGE = 20;

type Load =
  | { kind: "loading" }
  | { kind: "ready" }
  | { kind: "error"; message: string };

function problem(error: unknown) {
  if (
    error instanceof CallRequestError &&
    error.code === "provider_unavailable"
  )
    return "Your calls could not be loaded. Check that the Switchboard server is running, then try again.";
  return "Your calls could not be loaded. Try again.";
}

export function CallHistory() {
  const router = useRouter();
  const [calls, setCalls] = useState<readonly Call[]>([]);
  const [next, setNext] = useState<string | null>(null);
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [more, setMore] = useState<"idle" | "loading" | "failed">("idle");
  const [retry, setRetry] = useState(0);
  const generation = useRef(0);

  useFocusEffect(
    // biome-ignore lint/correctness/useExhaustiveDependencies: retry explicitly reloads the first page.
    useCallback(() => {
      const controller = new AbortController();
      const mine = ++generation.current;
      setLoad({ kind: "loading" });
      setMore("idle");
      listCalls(API_URL, { limit: PAGE }, controller.signal)
        .then((page) => {
          if (mine !== generation.current) return;
          setCalls(page.calls);
          setNext(page.next_cursor);
          setLoad({ kind: "ready" });
        })
        .catch((error) => {
          if (mine !== generation.current || controller.signal.aborted) return;
          // No session yet means this browser has not saved a call.
          if (
            error instanceof CallRequestError &&
            error.code === "unauthenticated"
          ) {
            setCalls([]);
            setNext(null);
            setLoad({ kind: "ready" });
            return;
          }
          setLoad({ kind: "error", message: problem(error) });
        });
      return () => controller.abort();
    }, [retry]),
  );

  async function loadMore() {
    if (!next || more === "loading") return;
    const mine = generation.current;
    setMore("loading");
    try {
      const page = await listCalls(API_URL, { limit: PAGE, cursor: next });
      if (mine !== generation.current) return;
      setCalls((current) => {
        const seen = new Set(current.map((c) => c.id));
        return [...current, ...page.calls.filter((c) => !seen.has(c.id))];
      });
      setNext(page.next_cursor);
      setMore("idle");
    } catch {
      if (mine === generation.current) setMore("failed");
    }
  }

  if (load.kind === "loading")
    return (
      <AppText accessibilityLiveRegion="polite" tone="muted">
        Loading your calls…
      </AppText>
    );
  if (load.kind === "error")
    return (
      <View style={s.state}>
        <AppText accessibilityRole="alert" tone="danger">
          {load.message}
        </AppText>
        <Button label="Try again" onPress={() => setRetry(retry + 1)} />
      </View>
    );
  if (calls.length === 0)
    return (
      <View style={s.state}>
        <AppText variant="heading" accessibilityRole="header">
          No calls yet.
        </AppText>
        <AppText tone="muted">
          Plan a reservation or appointment and Switchboard will make the call
          while you stay in control of every reply.
        </AppText>
        <View style={s.actions}>
          <Button label="Plan a call" onPress={() => router.push("/new")} />
          <Button
            label="See a sample call"
            variant="secondary"
            onPress={() => router.push("/calls/preview")}
          />
        </View>
      </View>
    );
  return (
    <View style={s.list}>
      {calls.map((call) => {
        const goal = describeGoal(call.goal);
        const status = statusBadge(call.status);
        const mode = modeBadge(call.mode);
        const action = historyAction(call);
        return (
          <View key={call.id} style={s.row}>
            <View style={s.rowText}>
              <AppText variant="heading" accessibilityRole="header">
                {callTitle(call)}
              </AppText>
              <AppText variant="label" tone="muted">
                {kindLabel(call.goal)} · {savedLabel(call.created_at)}
              </AppText>
              <AppText>
                {goal.what} · {goal.when}
              </AppText>
              <View style={s.badges}>
                <Badge label={status.label} tone={status.tone} />
                <Badge label={mode.label} tone={mode.tone} />
              </View>
            </View>
            <Button
              label={action.label}
              accessibilityLabel={`${action.label}: ${callTitle(call)}`}
              variant={
                action.label === "Return to call" ? "primary" : "secondary"
              }
              onPress={() => router.push(action.href as Href)}
            />
          </View>
        );
      })}
      {next ? (
        <View style={s.state}>
          {more === "failed" ? (
            <AppText accessibilityRole="alert" tone="danger">
              More calls could not be loaded. Try again.
            </AppText>
          ) : null}
          <Button
            label="Show older calls"
            variant="secondary"
            loading={more === "loading"}
            loadingLabel="Loading…"
            onPress={() => {
              void loadMore();
            }}
          />
        </View>
      ) : null}
    </View>
  );
}

const s = StyleSheet.create({
  list: { borderTopWidth: 1, borderColor: t.line },
  row: {
    flexDirection: "row",
    flexWrap: "wrap",
    alignItems: "center",
    justifyContent: "space-between",
    gap: t.space.lg,
    paddingVertical: t.space.xl,
    borderBottomWidth: 1,
    borderColor: t.line,
  },
  rowText: { flexGrow: 1, flexShrink: 1, flexBasis: 280, gap: t.space.sm },
  badges: { flexDirection: "row", flexWrap: "wrap", gap: t.space.sm },
  state: { gap: t.space.lg, paddingVertical: t.space.lg },
  actions: { flexDirection: "row", flexWrap: "wrap", gap: t.space.md },
});
