import { Image, Text, View } from "nsh";
import { Slider } from "nsh/base";
import { coverUrl, formatDuration, PlayerState } from "../api";
import { palette } from "../theme";

/** 底部迷你播放条：当前曲 + 三个控制 + 进度。点封面色块开播放页留给后续阶段。 */
export function MiniPlayer(props: {
  player: () => PlayerState | null;
  onToggle: () => void;
  onNext: () => void;
  onPrevious: () => void;
  onSeek: (positionMs: number) => void;
}) {
  const song = () => props.player()?.song;
  const hasSong = () => !!song();
  return (
    <View
      style={{
        height: 84,
        flexDirection: "row",
        alignItems: "center",
        gap: 14,
        paddingHorizontal: 18,
        backgroundColor: palette.panel,
        borderTopWidth: 1,
        borderTopColor: palette.border,
      }}
    >
      <View
        style={{
          width: 52,
          height: 52,
          borderRadius: 10,
          overflow: "hidden",
          backgroundColor: palette.panelSoft,
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        <If when={hasSong()} else={<Text style={{ color: palette.muted }}>♪</Text>}>
          <Image src={coverUrl(song()!.id)} style={{ width: 52, height: 52, objectFit: "cover" }} />
        </If>
      </View>

      <View style={{ flex: 1, gap: 3 }}>
        <Text style={{ fontSize: 14, fontWeight: "600", color: palette.text }}>
          {song()?.title ?? "未在播放"}
        </Text>
        <Text style={{ fontSize: 12, color: palette.muted }}>
          {props.player()?.playbackError ?? song()?.artist ?? ""}
        </Text>
      </View>

      <View style={{ width: 120, gap: 4 }}>
        <Slider
          accessibilityLabel="播放进度"
          value={props.player()?.positionMs ?? 0}
          max={Math.max(props.player()?.durationMs ?? 0, 1)}
          disabled={!props.player()?.durationMs}
          trackStyle={{ height: 16, justifyContent: "center" }}
          indicatorStyle={{ height: 3, borderRadius: 2, backgroundColor: palette.border }}
          rangeStyle={{ height: 3, borderRadius: 2, backgroundColor: palette.accent }}
          thumbStyle={{ width: 10, height: 10, borderRadius: 5, backgroundColor: palette.accent }}
          onChangeEnd={({ value }) => { if (typeof value === "number") props.onSeek(value); }}
        />
        <Text style={{ fontSize: 12, color: palette.muted }}>
          {`${formatDuration(props.player()?.positionMs ?? 0)} / ${formatDuration(props.player()?.durationMs ?? 0)}`}
        </Text>
      </View>

      <Control label="⏮" onPress={props.onPrevious} />
      <Control label={props.player()?.isPlaying ? "⏸" : "▶"} onPress={props.onToggle} primary />
      <Control label="⏭" onPress={props.onNext} />
    </View>
  );
}

function Control(props: { label: string; onPress: () => void; primary?: boolean }) {
  return (
    <View
      onPress={props.onPress}
      role="button"
      style={{
        width: props.primary ? 40 : 34,
        height: props.primary ? 40 : 34,
        borderRadius: 999,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: props.primary ? palette.accent : palette.panelSoft,
      }}
    >
      <Text style={{ fontSize: props.primary ? 16 : 14, color: palette.text }}>{props.label}</Text>
    </View>
  );
}
