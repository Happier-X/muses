import { Scroll, Text, View } from "nsh";
import { Album, Artist } from "../api";
import { palette } from "../theme";

export function AlbumsScreen(props: { albums: () => Album[] }) {
  return (
    <Scroll style={{ flex: 1 }}>
      <View style={{ padding: 24, gap: 8 }}>
        <Text style={{ fontSize: 20, fontWeight: "600", color: palette.text, marginBottom: 8 }}>
          专辑
        </Text>
        {props.albums().map((album) => (
          <View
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

export function ArtistsScreen(props: { artists: () => Artist[] }) {
  return (
    <Scroll style={{ flex: 1 }}>
      <View style={{ padding: 24, gap: 8 }}>
        <Text style={{ fontSize: 20, fontWeight: "600", color: palette.text, marginBottom: 8 }}>
          艺术家
        </Text>
        {props.artists().map((artist) => (
          <View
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
