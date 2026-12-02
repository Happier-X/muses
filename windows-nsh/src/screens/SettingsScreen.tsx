import { Text, View } from "nsh";
import { palette } from "../theme";

export function SettingsScreen(props: {
  status: () => string;
  songCount: () => number;
  albumCount: () => number;
  artistCount: () => number;
  onRefresh: () => void;
}) {
  return (
    <View style={{ flex: 1, padding: 24, gap: 18 }}>
      <Text style={{ fontSize: 20, fontWeight: "600", color: palette.text }}>设置</Text>

      <Card title="曲库">
        <Row label="歌曲" value={() => `${props.songCount()} 首`} />
        <Row label="专辑" value={() => `${props.albumCount()} 张`} />
        <Row label="艺术家" value={() => `${props.artistCount()} 位`} />
        <Action label="重新读取曲库" onPress={props.onRefresh} />
      </Card>

      <Card title="引擎">
        <Row label="连接状态" value={props.status} />
        <Row label="地址" value={() => "127.0.0.1:47821"} />
        <Text style={{ fontSize: 12, color: palette.muted, lineHeight: 18 }}>
          播放、曲库与歌词都由本机引擎进程提供；界面在 NSH 上原生渲染。打包阶段会由外壳进程负责拉起引擎。
        </Text>
      </Card>
    </View>
  );
}

function Card(props: { title: string; children: import("nsh").JSX.Element }) {
  return (
    <View style={{ backgroundColor: palette.panel, borderRadius: 14, padding: 16, gap: 10 }}>
      <Text style={{ fontSize: 13, fontWeight: "600", color: palette.muted }}>{props.title}</Text>
      {props.children}
    </View>
  );
}

function Row(props: { label: string; value: () => string }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center" }}>
      <Text style={{ flex: 1, fontSize: 13, color: palette.text }}>{props.label}</Text>
      <Text style={{ fontSize: 13, color: palette.muted }}>{props.value()}</Text>
    </View>
  );
}

function Action(props: { label: string; onPress: () => void }) {
  return (
    <View
      onPress={props.onPress}
      role="button"
      style={{
        alignSelf: "flex-start",
        paddingHorizontal: 14,
        paddingVertical: 8,
        borderRadius: 9,
        backgroundColor: palette.accent,
      }}
    >
      <Text style={{ fontSize: 13, color: palette.text }}>{props.label}</Text>
    </View>
  );
}
