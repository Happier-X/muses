import { cleanup, computed, effect, List, ListRef, Scroll, signal, Text, View } from "nsh";
import { engine, PlayerState } from "../api";
import { palette } from "../theme";

export function LyricsScreen(props: {
  player: () => PlayerState | null;
  onBack: () => void;
  onSeek: (positionMs: number) => void;
}) {
  const lyrics = signal<Awaited<ReturnType<typeof engine.lyrics>> | null>(null);
  const failed = signal(false);
  const following = signal(true);
  const list = signal<ListRef | null>(null);
  const songId = computed(() => props.player()?.songId);
  const lines = () => lyrics()?.lines ?? [];
  const currentLine = computed(() => {
    const position = props.player()?.positionMs ?? 0;
    return lines().findLastIndex((line) => line.timeMs <= position);
  });

  effect(() => {
    const ref = list();
    if (following() && ref && lines().length) {
      ref.scrollToIndex({ index: Math.max(0, currentLine()), viewPosition: 0.5 });
    }
  });

  effect(() => {
    const id = songId();
    lyrics.set(null);
    failed.set(false);
    if (!id) return;
    let active = true;
    cleanup(() => { active = false; });
    engine.lyrics(id).then(
      (result) => { if (active) lyrics.set(result); },
      () => { if (active) failed.set(true); },
    );
  });

  return (
    <View style={{ flex: 1 }}>
      <View style={{ padding: 24, gap: 12 }}>
        <View role="button" onPress={props.onBack}>
          <Text style={{ fontSize: 13, color: palette.accent }}>← 返回</Text>
        </View>
        <Text style={{ fontSize: 20, fontWeight: "600", color: palette.text }}>
          {props.player()?.song?.title ?? "歌词"}
        </Text>
        <If when={lines().length}>
          <View role="button" onPress={() => following.set(!following())}>
            <Text style={{ fontSize: 13, color: palette.accent }}>
              {following() ? "暂停跟随" : "跟随播放"}
            </Text>
          </View>
        </If>
      </View>
      <If when={lines().length} else={
        <Scroll style={{ flex: 1 }}>
          <Text style={{ paddingHorizontal: 24, fontSize: 15, color: palette.muted }}>
            {failed() ? "无法读取歌词" : !songId() ? "未在播放" : lyrics() ? (lyrics()?.text?.trim() || "暂无歌词") : "正在读取歌词…"}
          </Text>
        </Scroll>
      }>
        <List
          each={lines()}
          ref={(node) => { list.set(node); }}
          style={{ flex: 1 }}
        >
          {(line, index) => (
            <View
              role="button"
              onPress={() => props.onSeek(line().timeMs)}
              hoverStyle={{ backgroundColor: palette.panelSoft }}
              style={{ paddingHorizontal: 24, paddingVertical: 5 }}
            >
              <Text style={{ fontSize: 16, color: index() === currentLine() ? palette.accent : palette.text }}>
                {line().text}
              </Text>
            </View>
          )}
        </List>
      </If>
    </View>
  );
}
