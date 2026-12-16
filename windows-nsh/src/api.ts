// 引擎 RPC 客户端：引擎进程（engine-host）在本机回环端口上开 HTTP + JSON。
//
// 端口和 token 由 Rust 侧的 engine-supervisor 从握手文件里读出来，
// 应用启动时调 setEngineEndpoint() 设进来；这里不写死端口。

type Endpoint = { base: string; token: string };

let endpoint: Endpoint = { base: "http://127.0.0.1:47821", token: "" };

export function setEngineEndpoint(port: number, token: string) {
  endpoint = { base: `http://127.0.0.1:${port}`, token };
}

export type Song = {
  id: string;
  title: string;
  artist: string | null;
  album: string | null;
  durationMs: number;
  hasCover: boolean;
  audioQuality: string | null;
  sourceType: string;
};

export type Album = { id: string; title: string; artist: string | null; songCount: number };
export type Artist = { id: string; name: string; songCount: number };
export type SongScope = { albumId: string } | { artistId: string };

export type PlayerState = {
  songId: string | null;
  isPlaying: boolean;
  positionMs: number;
  durationMs: number;
  volume: number;
  status: string;
  playbackError: string | null;
  song?: Song;
  queue: string[];
};

async function call<T>(path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (endpoint.token !== "") headers["Authorization"] = `Bearer ${endpoint.token}`;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const response = await fetch(endpoint.base + path, {
    method: body === undefined ? "GET" : "POST",
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) {
    throw new Error((await response.json() as { error: string }).error);
  }
  return (await response.json()) as T;
}

export const engine = {
  songs: (query = "", scope?: SongScope) => {
    const params = Object.entries({ query, ...scope })
      .map(([key, value]) => `${key}=${encodeURIComponent(value)}`)
      .join("&");
    return call<{ total: number; songs: Song[] }>(`/library/songs?${params}`);
  },
  albums: () => call<{ albums: Album[] }>("/library/albums"),
  artists: () => call<{ artists: Artist[] }>("/library/artists"),
  refresh: () => call<Record<string, never>>("/library/refresh", {}),
  state: () => call<PlayerState>("/player/state"),
  play: (songId: string, scope?: SongScope) => call<PlayerState>("/player/play", { songId, ...scope }),
  toggle: () => call<PlayerState>("/player/toggle", {}),
  next: () => call<PlayerState>("/player/next", {}),
  previous: () => call<PlayerState>("/player/previous", {}),
  seek: (positionMs: number) => call<PlayerState>("/player/seek", { positionMs }),
  volume: (value: number) => call<PlayerState>("/player/volume", { value }),
  lyrics: (songId: string) =>
    call<{ text: string | null; lines?: { timeMs: number; text: string }[] }>(
      `/lyrics?songId=${encodeURIComponent(songId)}`,
    ),
};

// 图片组件没法带请求头，token 走查询参数（引擎对 /cover 两种都认）
export const coverUrl = (songId: string) =>
  `${endpoint.base}/cover?songId=${encodeURIComponent(songId)}&token=${encodeURIComponent(endpoint.token)}`;

export function formatDuration(ms: number): string {
  const total = Math.floor(ms / 1000);
  const minutes = Math.floor(total / 60);
  const seconds = total % 60;
  return `${minutes}:${seconds.toString().padStart(2, "0")}`;
}
