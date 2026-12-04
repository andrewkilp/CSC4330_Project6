// Post-call summary (#39, H2): outcome, what the business confirmed, the transcript
// turns that prove it, unresolved questions and next steps.
import {
  CallRequestError,
  type EventState,
  getCallRecord,
  getSummary,
  type Summary,
  selectTranscript,
  type Turn,
} from "@switchboard/api";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useEffect, useRef, useState } from "react";
import {
  ScrollView,
  StyleSheet,
  useWindowDimensions,
  View,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { AppText, Badge, Button, RuledPanel } from "../components";
import { theme as t } from "../theme";
import { modeBadge } from "./history-links";
import {
  businessTag,
  callTitle,
  kindLabel,
  statusBadge,
} from "./live-call/goal-text";
import { confirmedRows, outcomeBadge } from "./summary-text";

const API_URL = process.env.EXPO_PUBLIC_API_URL || "http://localhost:8080";

function clock(ms: number) {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
}

type Load =
  | { kind: "loading" }
  | { kind: "ready"; summary: Summary; record: EventState }
  | { kind: "live" }
  | { kind: "error"; message: string };

export default function CallSummary() {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const router = useRouter();
  const wide = useWindowDimensions().width >= t.layout.breakpoint;
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [retry, setRetry] = useState(0);
  const [focus, setFocus] = useState<string | null>(null);
  const scroll = useRef<ScrollView>(null);
  const offsets = useRef<Record<string, number>>({});
  const transcriptTop = useRef(0);

  // biome-ignore lint/correctness/useExhaustiveDependencies: retry explicitly reloads.
  useEffect(() => {
    const controller = new AbortController();
    setLoad({ kind: "loading" });
    Promise.all([
      getSummary(API_URL, id, controller.signal),
      getCallRecord(API_URL, id, controller.signal),
    ])
      .then(([summary, record]) => {
        if (!controller.signal.aborted)
          setLoad({ kind: "ready", summary, record });
      })
      .catch((error) => {
        if (controller.signal.aborted) return;
        if (error instanceof CallRequestError && error.code === "conflict") {
          setLoad({ kind: "live" });
          return;
        }
        setLoad({
          kind: "error",
          message:
            error instanceof CallRequestError &&
            error.code === "provider_unavailable"
              ? "The summary could not be loaded. Check that the Switchboard server is running, then try again."
              : error instanceof CallRequestError &&
                  (error.code === "not_found" ||
                    error.code === "unauthenticated")
                ? "This call was not found in your session."
                : "The summary could not be loaded. Try again.",
        });
      });
    return () => controller.abort();
  }, [id, retry]);

  const showTurn = (turnId: string) => {
    setFocus(turnId);
    const y = offsets.current[turnId];
    if (y !== undefined)
      scroll.current?.scrollTo({
        y: Math.max(0, transcriptTop.current + y - 24),
        animated: true,
      });
  };

  return (
    <SafeAreaView style={s.safe}>
      <ScrollView ref={scroll} contentContainerStyle={s.content}>
        <View style={s.top}>
          <AppText variant="label" tone="muted">
            SWITCHBOARD / CALL SUMMARY
          </AppText>
          <Button
            label="Calls"
            variant="secondary"
            onPress={() => router.push("/")}
          />
        </View>
        {load.kind === "loading" ? (
          <AppText accessibilityLiveRegion="polite" tone="muted">
            Preparing the summary…
          </AppText>
        ) : load.kind === "live" ? (
          <View style={s.section}>
            <AppText variant="heading" accessibilityRole="header">
              This call is still in progress.
            </AppText>
            <AppText tone="muted">
              The summary is ready once the call ends, so nothing is reported as
              booked before the business has finished.
            </AppText>
            <Button
              label="Return to call"
              onPress={() =>
                router.push(`/calls/${encodeURIComponent(id)}?live=1`)
              }
            />
          </View>
        ) : load.kind === "error" ? (
          <View style={s.section}>
            <AppText accessibilityRole="alert" tone="danger">
              {load.message}
            </AppText>
            <Button label="Try again" onPress={() => setRetry(retry + 1)} />
          </View>
        ) : (
          <Ready
            summary={load.summary}
            record={load.record}
            wide={wide}
            focus={focus}
            onShowTurn={showTurn}
            onTranscriptLayout={(y) => {
              transcriptTop.current = y;
            }}
            onTurnLayout={(turnId, y) => {
              offsets.current[turnId] = y;
            }}
            onOpenCall={() =>
              router.push(`/calls/${encodeURIComponent(id)}?live=1`)
            }
            onNewCall={() => router.push("/new")}
          />
        )}
      </ScrollView>
    </SafeAreaView>
  );
}

function Ready({
  summary,
  record,
  wide,
  focus,
  onShowTurn,
  onTranscriptLayout,
  onTurnLayout,
  onOpenCall,
  onNewCall,
}: {
  summary: Summary;
  record: EventState;
  wide: boolean;
  focus: string | null;
  onShowTurn: (id: string) => void;
  onTranscriptLayout: (y: number) => void;
  onTurnLayout: (id: string, y: number) => void;
  onOpenCall: () => void;
  onNewCall: () => void;
}) {
  const call = record.call;
  const { finalized } = selectTranscript(record);
  const byId = new Map<string, Turn>(finalized.map((turn) => [turn.id, turn]));
  const evidence = new Set(summary.evidence_turn_ids);
  const outcome = outcomeBadge(summary.outcome);
  const rows = call ? confirmedRows(summary.confirmed_details, call.goal) : [];
  const tag = call ? businessTag(call.goal) : "BUSINESS";
  return (
    <>
      <View style={s.section}>
        <AppText variant="display" accessibilityRole="header">
          {call ? callTitle(call) : summary.confirmed_details.business_name}
        </AppText>
        {call ? (
          <AppText variant="label" tone="muted">
            {kindLabel(call.goal)} · {statusBadge(call.status).label}
          </AppText>
        ) : null}
        <View style={s.badges}>
          <Badge label={outcome.label} tone={outcome.tone} />
          {call ? (
            <Badge
              label={modeBadge(call.mode).label}
              tone={modeBadge(call.mode).tone}
            />
          ) : null}
        </View>
        <AppText>{outcome.sentence}</AppText>
      </View>
      <View style={[s.columns, wide && s.columnsWide]}>
        <View style={[s.column, wide && s.columnWide]}>
          <RuledPanel title="What the business confirmed">
            <View style={s.list}>
              {rows.map((row) => (
                <View key={row.label} style={s.detail}>
                  <AppText variant="label" tone="muted">
                    {row.label}
                  </AppText>
                  <AppText tone={row.known ? "ink" : "muted"}>
                    {row.value}
                  </AppText>
                </View>
              ))}
            </View>
          </RuledPanel>
          <RuledPanel title="Evidence">
            <View style={s.list}>
              {summary.evidence_turn_ids.length === 0 ? (
                <AppText tone="muted">
                  No business turn confirmed or declined the request.
                </AppText>
              ) : (
                summary.evidence_turn_ids.map((turnId) => {
                  const turn = byId.get(turnId);
                  return (
                    <View key={turnId} style={s.quote}>
                      <AppText variant="mono" tone="muted">
                        {turn ? `[${clock(turn.started_at_ms)}] ${tag}` : tag}
                      </AppText>
                      <AppText>
                        “{turn?.text ?? "This turn is no longer available."}”
                      </AppText>
                      {turn ? (
                        <Button
                          label="Show in transcript"
                          variant="secondary"
                          onPress={() => onShowTurn(turnId)}
                        />
                      ) : null}
                    </View>
                  );
                })
              )}
            </View>
          </RuledPanel>
        </View>
        <View style={[s.column, wide && s.columnWide]}>
          <RuledPanel title="Still unresolved">
            <View style={s.list}>
              {summary.unresolved_questions.length === 0 ? (
                <AppText tone="muted">No open questions.</AppText>
              ) : (
                summary.unresolved_questions.map((q) => (
                  <AppText key={q}>• {q}</AppText>
                ))
              )}
            </View>
          </RuledPanel>
          <RuledPanel title="Next steps">
            <View style={s.list}>
              {summary.next_steps.map((step) => (
                <AppText key={step}>• {step}</AppText>
              ))}
            </View>
          </RuledPanel>
          <View style={s.badges}>
            <Button
              label="Open call record"
              variant="secondary"
              onPress={onOpenCall}
            />
            <Button label="Plan another call" onPress={onNewCall} />
          </View>
        </View>
      </View>
      <View
        style={s.section}
        onLayout={(e) => onTranscriptLayout(e.nativeEvent.layout.y)}
      >
        <AppText variant="label" tone="muted">
          TRANSCRIPT
        </AppText>
        {finalized.length === 0 ? (
          <AppText tone="muted">Nothing was said on this call.</AppText>
        ) : (
          finalized.map((turn) => {
            const isEvidence = evidence.has(turn.id);
            const business = turn.speaker === "business";
            return (
              <View
                key={turn.id}
                onLayout={(e) => onTurnLayout(turn.id, e.nativeEvent.layout.y)}
                style={[
                  s.turn,
                  isEvidence && s.evidence,
                  focus === turn.id && s.focused,
                ]}
                accessibilityLabel={`${business ? tag : "AI"} at ${clock(turn.started_at_ms)}${isEvidence ? ", evidence" : ""}: ${turn.text}`}
              >
                <AppText variant="mono" tone="muted">
                  [{clock(turn.started_at_ms)}]
                </AppText>
                <View style={s.turnBody}>
                  <View style={s.badges}>
                    <Badge
                      label={business ? tag : "AI"}
                      tone={business ? "danger" : "success"}
                    />
                    {isEvidence ? (
                      <Badge label="EVIDENCE" tone="warning" />
                    ) : null}
                  </View>
                  <AppText>{turn.text}</AppText>
                </View>
              </View>
            );
          })
        )}
      </View>
    </>
  );
}

const s = StyleSheet.create({
  safe: { flex: 1, backgroundColor: t.paper },
  content: {
    padding: 24,
    gap: 32,
    maxWidth: t.layout.maxWidth,
    width: "100%",
    alignSelf: "center",
  },
  top: {
    flexDirection: "row",
    justifyContent: "space-between",
    alignItems: "center",
    gap: 12,
  },
  section: { gap: 16 },
  badges: { flexDirection: "row", flexWrap: "wrap", gap: 8 },
  columns: { gap: 24 },
  columnsWide: { flexDirection: "row", alignItems: "flex-start" },
  column: { gap: 24 },
  columnWide: { flex: 1 },
  list: { gap: 12 },
  detail: { gap: 2 },
  quote: {
    gap: 8,
    borderLeftWidth: 2,
    borderColor: t.brass,
    paddingLeft: 14,
  },
  turn: {
    flexDirection: "row",
    gap: 16,
    padding: 8,
    borderRadius: t.radius,
  },
  turnBody: {
    flex: 1,
    gap: 6,
    borderLeftWidth: 1,
    borderColor: t.line,
    paddingLeft: 14,
  },
  evidence: { backgroundColor: t.wash },
  focused: { borderWidth: 2, borderColor: t.brass },
});
