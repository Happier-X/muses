import { Image, Text, View } from "nsh";
import { Slider } from "nsh/base";
import { coverUrl, formatDuration, PlayerState } from "../api";
import { palette } from "../theme";

/** 底部迷你播放条。 */
export function MiniPlayer(props: {
  player: () => PlayerState | null;
  onLyrics: () => void;
  onToggle: () => void;
  onNext: () => void;
  onPrevious: () => void;
  onSeek: (positionMs: number) => void;
  onVolume: (value: number) => void;
}) {
  const song = () => props.player()?.song;
  const coverSongId = () => {
    const current = song();
    return current?.hasCover ? current.id : null;
  };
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
        <Each of={[coverSongId()]}>
          {(coverId) => {
            const id = coverId();
            return id
              ? <Image src={coverUrl(id)} style={{ width: 52, height: 52, objectFit: "cover" }} />
              : <Text style={{ color: palette.muted }}>♪</Text>;
          }}
        </Each>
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
      <If when={props.player()?.songId}>
        <Control label="歌词" onPress={props.onLyrics} />
      </If>
      <View style={{ width: 88, gap: 4 }}>
        <Slider
          accessibilityLabel="音量"
          value={props.player()?.volume ?? 100}
          disabled={!props.player()}
          trackStyle={{ height: 16, justifyContent: "center" }}
          indicatorStyle={{ height: 3, borderRadius: 2, backgroundColor: palette.border }}
          rangeStyle={{ height: 3, borderRadius: 2, backgroundColor: palette.accent }}
          thumbStyle={{ width: 10, height: 10, borderRadius: 5, backgroundColor: palette.accent }}
          onChangeEnd={({ value }) => { if (typeof value === "number") props.onVolume(value); }}
        />
        <Text style={{ fontSize: 12, color: palette.muted }}>
          {`音量 ${props.player()?.volume ?? 100}%`}
        </Text>
      </View>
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
