import { cleanup, effect, mount, signal, Text, View } from "nsh";
import { Application } from "nsh/desktop";
import { Engine } from "engine-supervisor";
import { Album, Artist, engine, PlayerState, setEngineEndpoint, Song, SongScope } from "./src/api";
import { MiniPlayer } from "./src/components/MiniPlayer";
import { AlbumsScreen, ArtistsScreen, LibraryDetail } from "./src/screens/LibraryScreens";
import { LyricsScreen } from "./src/screens/LyricsScreen";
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
  const ready = signal(false);
  const player = signal<PlayerState | null>(null);
  const songs = signal<Song[]>([]);
  const albums = signal<Album[]>([]);
  const artists = signal<Artist[]>([]);
  const detail = signal<{ title: string; scope: SongScope; songs?: Song[]; error?: string } | null>(null);
  const lyricsOpen = signal(false);
  const currentSongId = () => player()?.songId ?? null;

  // 引擎由 Rust 侧看护：已经在跑就直接接上，没跑就拉起来（等握手文件）
  let spawned = false;
  let syncingPlayer = false;

  async function boot() {
    const info = JSON.parse(await Engine.ensure()) as { port: number; token: string; spawned: boolean };
    spawned = info.spawned;
    setEngineEndpoint(info.port, info.token);
    ready.set(true);
  }

  async function syncPlayer() {
    if (syncingPlayer) return;
    syncingPlayer = true;
    try {
      player.set(await engine.state());
      status.set("已连接");
    } catch {
      status.set("无法读取播放状态");
    } finally {
      syncingPlayer = false;
    }
  }

  async function syncSongs() {
    try {
      songs.set((await engine.songs(query())).songs);
    } catch {
      status.set("无法读取歌曲");
    }
  }

  async function syncLibrary() {
    albums.set((await engine.albums()).albums);
    artists.set((await engine.artists()).artists);
  }

  async function play(songId: string, scope?: SongScope) {
    try {
      player.set(await engine.play(songId, scope));
    } catch (error) {
      status.set(`无法播放曲目：${error}`);
    }
  }

  async function seek(positionMs: number) {
    try {
      player.set(await engine.seek(positionMs));
    } catch (error) {
      status.set(`无法跳转播放进度：${error}`);
    }
  }

  async function openDetail(title: string, scope: SongScope) {
    const selection = { title, scope };
    detail.set(selection);
    try {
      const { songs } = await engine.songs("", scope);
      if (detail() === selection) detail.set({ ...selection, songs });
    } catch {
      if (detail() === selection) detail.set({ ...selection, error: "无法读取曲目" });
    }
  }

  // 搜索词变化后 200ms 才查一次，输入过程中不打满引擎
  effect(() => {
    if (!ready()) return;
    query();
    const id = setTimeout(syncSongs, 200);
    cleanup(() => clearTimeout(id));
  });

  effect(() => {
    if (!ready()) return;
    void syncPlayer();
    const id = setInterval(syncPlayer, 700);
    cleanup(() => clearInterval(id));
  });

  effect(() => {
    boot().then(syncLibrary, (e) => {
      status.set(`引擎启动失败：${e}`);
    }).catch(() => status.set("无法读取专辑和艺术家"));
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
                onPress={() => {
                  lyricsOpen.set(false);
                  detail.set(null);
                  tab.set(item().key);
                }}
              />
            )}
          </Each>
          <View style={{ flex: 1 }} />
          <Text style={{ fontSize: 11, color: palette.muted, padding: 10 }}>{status()}</Text>
        </View>

        <View style={{ flex: 1 }}>
          <If when={tab() === "songs" && !lyricsOpen()}>
            <SongsScreen
              songs={songs}
              query={query}
              currentId={currentSongId}
              onQuery={(value) => query.set(value)}
              onPlay={play}
            />
          </If>
          <If when={tab() === "albums" && !detail() && !lyricsOpen()}>
            <AlbumsScreen albums={albums} onOpen={(album) => openDetail(album.title, { albumId: album.id })} />
          </If>
          <If when={tab() === "artists" && !detail() && !lyricsOpen()}>
            <ArtistsScreen artists={artists} onOpen={(artist) => openDetail(artist.name, { artistId: artist.id })} />
          </If>
          <If when={detail() && !lyricsOpen()}>
            <LibraryDetail
              title={detail()!.title}
              songs={() => detail()?.songs}
              error={detail()?.error}
              currentId={currentSongId}
              onBack={() => detail.set(null)}
              onPlay={(songId) => play(songId, detail()!.scope)}
            />
          </If>
          <If when={tab() === "settings" && !lyricsOpen()}>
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
          <If when={lyricsOpen()}>
            <LyricsScreen player={player} onBack={() => lyricsOpen.set(false)} onSeek={seek} />
          </If>
        </View>
      </View>

      <MiniPlayer
        player={player}
        onLyrics={() => lyricsOpen.set(!lyricsOpen())}
        onToggle={() => {
          engine.toggle().then((state) => player.set(state));
        }}
        onNext={() => {
          engine.next().then((state) => player.set(state));
        }}
        onPrevious={() => {
          engine.previous().then((state) => player.set(state));
        }}
        onSeek={seek}
        onVolume={(value) => {
          engine.volume(value).then((state) => player.set(state));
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
