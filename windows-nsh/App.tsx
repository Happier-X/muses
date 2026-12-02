import { cleanup, effect, mount, signal, Text, View } from "nsh";
import { Application } from "nsh/desktop";
import { Engine } from "engine-supervisor";
import { Album, Artist, engine, PlayerState, setEngineEndpoint, Song } from "./src/api";
import { MiniPlayer } from "./src/components/MiniPlayer";
import { AlbumsScreen, ArtistsScreen } from "./src/screens/LibraryScreens";
import { SettingsScreen } from "./src/screens/SettingsScreen";
import { SongsScreen } from "./src/screens/SongsScreen";
import { palette } from "./src/theme";

type Tab = "songs" | "albums" | "artists" | "settings";

const NAV: { key: Tab; label: string }[] = [
  { key: "songs", label: "歌曲" },
  { key: "albums", label: "专辑" },
  { key: "artists", label: "艺术家" },
  { key: "settings", label: "设置" },
];

function App() {
  const tab = signal<Tab>("songs");
  const query = signal("");
  const status = signal("启动引擎…");
  const player = signal<PlayerState | null>(null);
  const songs = signal<Song[]>([]);
  const albums = signal<Album[]>([]);
  const artists = signal<Artist[]>([]);

  // 引擎由 Rust 侧看护：已经在跑就直接接上，没跑就拉起来（等握手文件）
  let spawned = false;

  async function boot() {
    const info = JSON.parse(await Engine.ensure()) as { port: number; token: string; spawned: boolean };
    spawned = info.spawned;
    setEngineEndpoint(info.port, info.token);
    status.set(spawned ? "引擎已启动" : "已连接");
    await syncPlayer();
    await syncSongs();
    await syncLibrary();
  }

  async function syncPlayer() {
    try {
      player.set(await engine.state());
      status.set("已连接");
    } catch {
      status.set("引擎未启动");
    }
  }

  async function syncSongs() {
    try {
      songs.set((await engine.songs(query())).songs);
      status.set("已连接");
    } catch {
      status.set("引擎未启动");
    }
  }

  async function syncLibrary() {
    albums.set((await engine.albums()).albums);
    artists.set((await engine.artists()).artists);
  }

  async function play(songId: string) {
    player.set(await engine.play(songId));
  }

  // 搜索词变化后 200ms 才查一次，输入过程中不打满引擎
  effect(() => {
    query();
    const id = setTimeout(syncSongs, 200);
    cleanup(() => clearTimeout(id));
  });

  // 播放状态轮询（下一步换引擎的 SSE 推送）
  effect(() => {
    const id = setInterval(syncPlayer, 700);
    cleanup(() => clearInterval(id));
  });

  effect(() => {
    boot().catch((e) => status.set(`引擎没起来：${e}`));
    // 只关自己拉起来的引擎；开发时手动起的引擎留着，避免每次关窗都重来
    const stop = Application.on("quit", () => {
      if (spawned) return Engine.stop().then(() => {});
    });
    cleanup(stop);
  });

  return (
    <View style={{ flex: 1, backgroundColor: palette.bg }}>
      <View style={{ flex: 1, flexDirection: "row" }}>
        <View
          style={{
            width: 208,
            backgroundColor: palette.panel,
            borderRightWidth: 1,
            borderRightColor: palette.border,
            paddingTop: 22,
            paddingHorizontal: 14,
            gap: 4,
          }}
        >
          <Text style={{ fontSize: 17, fontWeight: "700", color: palette.text, paddingHorizontal: 10 }}>
            Muses
          </Text>
          <View style={{ height: 14 }} />
          <Each of={NAV}>
            {(item) => (
              <NavItem
                label={item().label}
                active={() => tab() === item().key}
                onPress={() => tab.set(item().key)}
              />
            )}
          </Each>
          <View style={{ flex: 1 }} />
          <Text style={{ fontSize: 11, color: palette.muted, padding: 10 }}>{status()}</Text>
        </View>

        <View style={{ flex: 1 }}>
          <If when={tab() === "songs"}>
            <SongsScreen
              songs={songs}
              query={query}
              currentId={() => player()?.songId ?? null}
              onQuery={(value) => query.set(value)}
              onPlay={play}
            />
          </If>
          <If when={tab() === "albums"}>
            <AlbumsScreen albums={albums} />
          </If>
          <If when={tab() === "artists"}>
            <ArtistsScreen artists={artists} />
          </If>
          <If when={tab() === "settings"}>
            <SettingsScreen
              status={status}
              songCount={() => songs().length}
              albumCount={() => albums().length}
              artistCount={() => artists().length}
              onRefresh={() => {
                engine.refresh().then(() => {
                  syncSongs();
                  syncLibrary();
                });
              }}
            />
          </If>
        </View>
      </View>

      <MiniPlayer
        player={player}
        onToggle={() => {
          engine.toggle().then((state) => player.set(state));
        }}
        onNext={() => {
          engine.next().then((state) => player.set(state));
        }}
        onPrevious={() => {
          engine.previous().then((state) => player.set(state));
        }}
        onSeek={(positionMs) => {
          engine.seek(positionMs).then((state) => player.set(state));
        }}
      />
    </View>
  );
}

function NavItem(props: { label: string; active: () => boolean; onPress: () => void }) {
  return (
    <View
      onPress={props.onPress}
      role="button"
      style={{
        paddingHorizontal: 10,
        paddingVertical: 9,
        borderRadius: 9,
        backgroundColor: props.active() ? palette.panelSoft : undefined,
      }}
    >
      <Text
        style={{
          fontSize: 13,
          color: props.active() ? palette.text : palette.muted,
          fontWeight: props.active() ? "600" : "400",
        }}
      >
        {props.label}
      </Text>
    </View>
  );
}

mount(() => <App />);
