package com.muses.player.core.data.repository
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.playback.PlayerConfig
import com.muses.player.core.model.playback.QueueItem
import com.muses.player.core.model.playback.SavedOnlineSong
import com.muses.player.core.model.playback.RecentPlayEntry
import com.muses.player.core.model.playback.onlineSong
import com.muses.player.core.model.Song
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject

/**
 * 播放快照 + 播放器配置持久化（任务 08-25-native-playback-persistence / P0）。
 *
 * 规格书 = src/features/player/queue.ts + session.ts：
 * - 队列+会话合并为单个 JSON snapshot key `playback_snapshot`（原子恢复语义，见 design.md D3）
 * - 配置独立 key `playback_config`
 * - schema 带 version；宽松解析回退默认值（对齐 Web isRecord/isQueueItem 校验风格）
 */
class PlaybackStateRepository constructor(private val dataStore: DataStore<Preferences>) {

    companion object {
        private val SNAPSHOT_KEY = stringPreferencesKey("playback_snapshot")
        private val CONFIG_KEY = stringPreferencesKey("playback_config")

    }

    // ── 数据结构 ──────────────────────────────────────────

    /** 队列+会话合并快照（恢复时一次性读取） */
    @kotlinx.serialization.Serializable
    data class PlaybackSnapshot(
        val items: List<QueueItem> = emptyList(),
        val originalOrder: List<QueueItem> = emptyList(),
        val shuffleOrder: List<QueueItem>? = null,
        val currentIndex: Int = -1,
        val positionMs: Long = 0L,
        val currentSongId: String? = null,
        val onlineSongs: List<SavedOnlineSong> = emptyList(),
    ) {
        /** 新快照优先；旧版仅 ID 快照从播放历史补救已播放过的在线歌曲。 */
        fun restoreOnlineSongs(recent: List<RecentPlayEntry> = emptyList()): List<Song> {
            val queued = items.map { it.songId }.toSet()
            return (onlineSongs.mapNotNull { it.toSong() } + recent.mapNotNull { it.onlineSong() })
                .filter { it.id in queued }.distinctBy { it.id }
        }
    }

    // ── JSON 编解码 ───────────────────────────────────────

    private inline fun <reified T> decode(cmd: String, raw: String?, removed: Set<String> = emptySet()): T? {
        val doc = raw?.let { runCatching { Json.parseToJsonElement(it) }.getOrNull() as? JsonObject } ?: return null
        return workflow<T>("playback") {
            put("cmd", cmd)
            put("doc", doc)
            put("remove", payload(removed))
        }
    }

    private inline fun <reified T> encode(cmd: String, value: T): String = workflow<JsonObject>("playback") {
        put("cmd", cmd)
        put("doc", payload(value))
    }.toString()

    suspend fun readSnapshot(): PlaybackSnapshot? =
        decode<PlaybackSnapshot>("read", dataStore.data.first()[SNAPSHOT_KEY])

    suspend fun writeSnapshot(snapshot: PlaybackSnapshot) {
        dataStore.edit { prefs ->
            prefs[SNAPSHOT_KEY] = encode("write", snapshot)
        }
    }

    suspend fun clearSnapshot() {
        dataStore.edit { prefs -> prefs.remove(SNAPSHOT_KEY) }
    }

    /** 删除快照中指定歌曲（删源时清理，避免恢复/底部栏残留已删歌曲） */
    suspend fun removeSongs(songIds: Set<String>) {
        if (songIds.isEmpty()) return
        dataStore.edit { prefs ->
            val next = decode<PlaybackSnapshot>("read", prefs[SNAPSHOT_KEY], songIds) ?: return@edit
            if (next.items.isEmpty()) prefs.remove(SNAPSHOT_KEY) else prefs[SNAPSHOT_KEY] = encode("write", next)
        }
    }

    suspend fun readConfig(): PlayerConfig =
        decode<PlayerConfig>("config", dataStore.data.first()[CONFIG_KEY]) ?: PlayerConfig()

    suspend fun writeConfig(config: PlayerConfig) {
        dataStore.edit { prefs -> prefs[CONFIG_KEY] = encode("writeConfig", config) }
    }

    suspend fun writeSession(snapshot: PlaybackSnapshot, config: PlayerConfig) {
        dataStore.edit { prefs ->
            prefs[SNAPSHOT_KEY] = encode("write", snapshot)
            prefs[CONFIG_KEY] = encode("writeConfig", config)
        }
    }
}
