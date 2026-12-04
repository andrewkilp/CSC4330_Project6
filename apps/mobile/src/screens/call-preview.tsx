import { getHealth } from "@switchboard/api";
import { useRouter } from "expo-router";
import { useState } from "react";
import {
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  useWindowDimensions,
  View,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { theme as t } from "../theme";
import { CallHistory } from "./call-history";

type Page = "Calls" | "Settings";

function Button({
  label,
  onPress,
  destructive = false,
  secondary = false,
  disabled = false,
}: {
  label: string;
  onPress: () => void;
  destructive?: boolean;
  secondary?: boolean;
  disabled?: boolean;
}) {
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [
        s.button,
        secondary && s.secondary,
        destructive && s.destructive,
        (disabled || pressed) && { opacity: 0.55 },
      ]}
    >
      <Text style={[s.buttonText, secondary && { color: t.ink }]}>{label}</Text>
    </Pressable>
  );
}

export default function CallPreview() {
  const router = useRouter();
  const wide = useWindowDimensions().width >= 1000;
  const [page, setPage] = useState<Page>("Calls");
  const [health, setHealth] = useState("Not checked");
  const [checking, setChecking] = useState(false);

  async function checkServer() {
    setChecking(true);
    try {
      const result = await getHealth(
        process.env.EXPO_PUBLIC_API_URL || "http://localhost:8080",
        AbortSignal.timeout(5000),
      );
      setHealth(`${result.status} / ${result.mode}`);
    } catch {
      setHealth(
        "Server unavailable. Start moon run api:dev and check EXPO_PUBLIC_API_URL.",
      );
    } finally {
      setChecking(false);
    }
  }
  return (
    <SafeAreaView style={s.safe}>
      <View style={[s.shell, wide && s.shellWide]}>
        <View style={[s.nav, wide && s.navWide]}>
          <View>
            <Text style={s.mark}>◉</Text>
            <Text style={s.brand}>Switchboard</Text>
            <Text style={s.eyebrow}>A LITTLE HELP ON THE LINE</Text>
          </View>
          <View style={[s.navLinks, wide && { flexDirection: "column" }]}>
            {(["Calls", "New call", "Settings"] as const).map((item) => (
              <Pressable
                key={item}
                accessibilityRole="button"
                accessibilityState={{ selected: page === item }}
                onPress={() =>
                  item === "New call" ? router.push("/new") : setPage(item)
                }
                style={[
                  s.navItem,
                  page === item && { backgroundColor: t.green },
                ]}
              >
                <Text style={[s.navLabel, page === item && { color: t.white }]}>
                  {item}
                </Text>
              </Pressable>
            ))}
          </View>
          {wide && (
            <Text style={s.navFooter}>
              CSC 4330 / PROJECT 06{"\n\n"}Reservations. Appointments.{"\n"}You
              set the direction.
            </Text>
          )}
        </View>
        <ScrollView
          style={s.main}
          contentContainerStyle={s.mainContent}
          keyboardShouldPersistTaps="handled"
        >
          <View style={s.topline}>
            <Text style={s.eyebrow}>YOUR PERSONAL PHONE CONCIERGE</Text>
          </View>
          {page === "Calls" ? (
            <>
              <View style={s.headingRow}>
                <View style={{ flex: 1, minWidth: 240 }}>
                  <Text accessibilityRole="header" style={s.heading}>
                    Your calls
                  </Text>
                  <Text style={s.subtitle}>RESERVATIONS AND APPOINTMENTS</Text>
                </View>
                <Button
                  label="Plan a call"
                  onPress={() => router.push("/new")}
                />
              </View>
              <CallHistory />
            </>
          ) : (
            <>
              <Text accessibilityRole="header" style={s.heading}>
                Keep it simple.
              </Text>
              <Text style={s.subtitle}>CONNECTION & PROVIDERS</Text>
              <Text style={s.smallHeading}>Template mode</Text>
              <Text style={s.body}>
                No API keys are required for the design preview. Real calling,
                live transcription and Claude responses will be implemented
                through the project issues.
              </Text>
              <Text style={s.smallHeading}>API readiness</Text>
              <Text accessibilityLiveRegion="polite" style={s.body}>
                {health}
              </Text>
              <Button
                label={checking ? "Checking…" : "Check API connection"}
                disabled={checking}
                onPress={() => {
                  void checkServer();
                }}
              />
              <Text style={s.help}>
                Provider secrets belong in the server environment. The app never
                asks for them.
              </Text>
            </>
          )}
          <Text style={s.footer}>
            SWITCHBOARD / BUILT FOR THE CONVERSATIONS THAT MOVE YOUR DAY FORWARD
          </Text>
        </ScrollView>
      </View>
    </SafeAreaView>
  );
}

const serif = Platform.OS === "android" ? "serif" : "Georgia";
const mono = Platform.OS === "ios" ? "Menlo" : "monospace";
const s = StyleSheet.create({
  safe: { flex: 1, backgroundColor: t.paper },
  shell: { flex: 1 },
  shellWide: { flexDirection: "row" },
  nav: { padding: 20, borderBottomWidth: 1, borderColor: t.line, gap: 20 },
  navWide: {
    width: 230,
    borderRightWidth: 1,
    borderBottomWidth: 0,
    paddingTop: 38,
  },
  mark: { fontSize: 42, color: t.green },
  brand: { fontFamily: serif, fontSize: 30, fontWeight: "700", color: t.ink },
  eyebrow: { fontSize: 10, letterSpacing: 2, color: t.muted, lineHeight: 18 },
  navLinks: { flexDirection: "row", gap: 8 },
  navItem: { paddingHorizontal: 16, paddingVertical: 14, borderRadius: 5 },
  navLabel: { fontSize: 16, color: t.ink },
  navFooter: {
    marginTop: "auto",
    fontSize: 11,
    color: t.muted,
    lineHeight: 20,
  },
  main: { flex: 1 },
  mainContent: { padding: 24, gap: 20 },
  topline: {
    flexDirection: "row",
    justifyContent: "space-between",
    flexWrap: "wrap",
    gap: 8,
  },
  previewTag: {
    fontFamily: mono,
    fontSize: 10,
    // Brass text is 3.87:1 on paper; muted ink meets 4.5:1.
    color: t.muted,
    letterSpacing: 1,
  },
  headingRow: {
    flexDirection: "row",
    gap: 16,
    alignItems: "center",
    flexWrap: "wrap",
  },
  heading: {
    fontFamily: serif,
    fontWeight: "700",
    fontSize: 36,
    color: t.ink,
    lineHeight: 43,
  },
  subtitle: {
    fontSize: 10,
    letterSpacing: 2,
    color: t.muted,
    marginTop: 12,
    lineHeight: 18,
  },
  status: {
    backgroundColor: t.wash,
    padding: 10,
    color: t.green,
    fontFamily: mono,
    fontSize: 11,
  },
  notice: { fontSize: 13, color: t.muted, lineHeight: 20 },
  workspace: { borderTopWidth: 1, borderBottomWidth: 1, borderColor: t.line },
  transcript: { flex: 1, paddingVertical: 24, paddingRight: 16, gap: 25 },
  sectionLabel: {
    fontSize: 10,
    letterSpacing: 2,
    color: t.muted,
    marginTop: 8,
  },
  turn: { flexDirection: "row", gap: 16 },
  time: { fontFamily: mono, fontSize: 11, color: t.muted, paddingTop: 4 },
  turnBody: { flex: 1, borderLeftWidth: 1, paddingLeft: 16, gap: 7 },
  speaker: { fontSize: 10, fontWeight: "700", letterSpacing: 1 },
  body: { fontSize: 16, lineHeight: 25, color: t.ink },
  transcriptFoot: { fontSize: 12, color: t.muted, lineHeight: 20 },
  rail: { paddingVertical: 24, paddingHorizontal: 16, gap: 18 },
  smallHeading: {
    fontFamily: serif,
    fontSize: 25,
    fontWeight: "700",
    color: t.ink,
  },
  goalBox: {
    padding: 18,
    borderWidth: 1,
    borderColor: t.green,
    borderRadius: 5,
  },
  help: { fontSize: 13, lineHeight: 20, color: t.muted },
  input: {
    borderWidth: 1,
    borderColor: t.green,
    borderRadius: 5,
    padding: 16,
    fontSize: 16,
    color: t.ink,
    minHeight: 58,
    textAlignVertical: "top",
  },
  reply: { backgroundColor: t.wash, minHeight: 110 },
  composer: { gap: 16 },
  actions: { flexDirection: "row", flexWrap: "wrap", gap: 12 },
  button: {
    backgroundColor: t.green,
    borderWidth: 1,
    borderColor: t.green,
    borderRadius: 5,
    paddingVertical: 15,
    paddingHorizontal: 18,
    justifyContent: "center",
    minHeight: 48,
  },
  secondary: { backgroundColor: t.paper },
  destructive: { backgroundColor: t.vermilion, borderColor: t.vermilion },
  buttonText: {
    color: t.white,
    fontSize: 14,
    fontWeight: "600",
    textAlign: "center",
  },
  footer: {
    fontSize: 9,
    letterSpacing: 1.5,
    color: t.muted,
    lineHeight: 18,
    marginTop: 20,
  },
});
