import { Scroll, Text, View } from "nsh";
import { Album, Artist, Song } from "../api";
import { palette } from "../theme";
import { SongList } from "./SongsScreen";

export function AlbumsScreen(props: { albums: () => Album[]; onOpen: (album: Album) => void }) {
  return (
    <Scroll style={{ flex: 1 }}>
      <View style={{ padding: 24, gap: 8 }}>
        <Text style={{ fontSize: 20, fontWeight: "600", color: palette.text, marginBottom: 8 }}>
          专辑
        </Text>
        {props.albums().map((album) => (
          <View
            role="button"
            onPress={() => props.onOpen(album)}
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: 12,
              paddingVertical: 10,
              borderBottomWidth: 1,
              borderBottomColor: palette.border,
            }}
          >
            <View style={{ flex: 1, gap: 2 }}>
              <Text style={{ fontSize: 14, color: palette.text }}>{album.title}</Text>
              <Text style={{ fontSize: 12, color: palette.muted }}>{album.artist ?? "未知"}</Text>
            </View>
            <Text style={{ fontSize: 12, color: palette.muted }}>{`${album.songCount} 首`}</Text>
          </View>
        ))}
      </View>
    </Scroll>
  );
}

export function ArtistsScreen(props: { artists: () => Artist[]; onOpen: (artist: Artist) => void }) {
  return (
    <Scroll style={{ flex: 1 }}>
      <View style={{ padding: 24, gap: 8 }}>
        <Text style={{ fontSize: 20, fontWeight: "600", color: palette.text, marginBottom: 8 }}>
          艺术家
        </Text>
        {props.artists().map((artist) => (
          <View
            role="button"
            onPress={() => props.onOpen(artist)}
            style={{
              flexDirection: "row",
              alignItems: "center",
              paddingVertical: 10,
              borderBottomWidth: 1,
              borderBottomColor: palette.border,
            }}
          >
            <Text style={{ flex: 1, fontSize: 14, color: palette.text }}>{artist.name}</Text>
            <Text style={{ fontSize: 12, color: palette.muted }}>{`${artist.songCount} 首`}</Text>
          </View>
        ))}
      </View>
    </Scroll>
  );
}

export function LibraryDetail(props: {
  title: string;
  songs: () => Song[] | undefined;
  error: string | undefined;
  currentId: () => string | null;
  onBack: () => void;
  onPlay: (songId: string) => void;
}) {
  return (
    <View style={{ flex: 1 }}>
      <View style={{ padding: 24, gap: 12 }}>
        <View role="button" onPress={props.onBack}>
          <Text style={{ fontSize: 13, color: palette.accent }}>← 返回列表</Text>
        </View>
        <Text style={{ fontSize: 20, fontWeight: "600", color: palette.text }}>{props.title}</Text>
      </View>
      <If when={props.songs()?.length} else={
        <Text style={{ paddingHorizontal: 24, fontSize: 13, color: palette.muted }}>
          {props.error ?? (props.songs() ? "暂无曲目" : "正在读取曲目…")}
        </Text>
      }>
        <SongList songs={() => props.songs() ?? []} currentId={props.currentId} onPlay={props.onPlay} />
      </If>
    </View>
  );
}
