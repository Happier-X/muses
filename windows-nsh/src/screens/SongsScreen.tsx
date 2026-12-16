import { Scroll, Text, View } from "nsh";
import { Input } from "nsh/base";
import { formatDuration, Song } from "../api";
import { palette } from "../theme";

export function SongsScreen(props: {
  songs: () => Song[];
  query: () => string;
  currentId: () => string | null;
  onQuery: (value: string) => void;
  onPlay: (songId: string) => void;
}) {
  return (
    <View style={{ flex: 1 }}>
      <View style={{ paddingHorizontal: 24, paddingTop: 20, paddingBottom: 12 }}>
        <Input
          value={props.query()}
          onChange={({ value }) => props.onQuery(value)}
          placeholder="搜索歌曲、歌手、专辑"
          style={{
            height: 38,
            borderRadius: 10,
            paddingHorizontal: 12,
            fontSize: 13,
            color: palette.text,
            backgroundColor: palette.panelSoft,
          }}
        />
      </View>
      <SongList songs={props.songs} currentId={props.currentId} onPlay={props.onPlay} />
    </View>
  );
}

export function SongList(props: {
  songs: () => Song[];
  currentId: () => string | null;
  onPlay: (songId: string) => void;
}) {
  return (
    <Scroll style={{ flex: 1 }}>
      <View>
        <Each of={props.songs()} key={(song) => song.id}>
          {(song) => (
            <SongRow
              song={song()}
              isCurrent={() => props.currentId() === song().id}
              onPlay={() => props.onPlay(song().id)}
            />
          )}
        </Each>
        <View style={{ height: 12 }} />
      </View>
    </Scroll>
  );
}

function SongRow(props: { song: Song; isCurrent: () => boolean; onPlay: () => void }) {
  const active = () => props.isCurrent();
  return (
    <View
      onPress={props.onPlay}
      style={{
        height: 58,
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        paddingHorizontal: 24,
        backgroundColor: active() ? palette.panelSoft : undefined,
      }}
    >
      <View
        style={{
          width: 6,
          height: 6,
          borderRadius: 3,
          backgroundColor: active() ? palette.accent : palette.border,
        }}
      />
      <View style={{ flex: 1, gap: 2 }}>
        <Text
          style={{
            fontSize: 14,
            color: active() ? palette.accent : palette.text,
            numberOfLines: 1,
            textOverflow: "ellipsis",
          }}
        >
          {props.song.title}
        </Text>
        <Text style={{ fontSize: 12, color: palette.muted, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {props.song.artist ?? "未知歌手"}
        </Text>
      </View>
      <Text style={{ fontSize: 12, color: palette.muted, numberOfLines: 1, textOverflow: "ellipsis" }}>
        {props.song.album ?? ""}
      </Text>
      <Text style={{ fontSize: 12, color: palette.muted, width: 48, textAlign: "right" }}>
        {formatDuration(props.song.durationMs)}
      </Text>
    </View>
  );
}
