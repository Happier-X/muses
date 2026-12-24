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
            return hostResult(HostApi.listeningFlowRestore(
                queued = payload(items.map { it.songId }),
                saved = payload(onlineSongs),
                recent = payload(recent),
            ))
        }
    }

    suspend fun readSnapshot(): PlaybackSnapshot? =
        hostResult(HostApi.sessionRead(dataStore.data.first()[SNAPSHOT_KEY]))

    suspend fun readConfig(): PlayerConfig =
        hostResult<PlayerConfig?>(HostApi.sessionConfig(dataStore.data.first()[CONFIG_KEY])) ?: PlayerConfig()

    suspend fun clearSnapshot() {
        dataStore.edit { it.remove(SNAPSHOT_KEY) }
    }

    private suspend fun commit(plan: (Preferences) -> String) {
        dataStore.edit { prefs ->
            val patch = hostResult<JsonObject?>(plan(prefs)) ?: return@edit
            if ("clear" in patch) prefs.remove(SNAPSHOT_KEY)
            patch["snapshot"]?.let { prefs[SNAPSHOT_KEY] = it.toString() }
            patch["config"]?.let { prefs[CONFIG_KEY] = it.toString() }
        }
    }

    suspend fun removeSongs(songIds: Set<String>) {
        if (songIds.isNotEmpty()) commit { HostApi.sessionRemove(it[SNAPSHOT_KEY], payload(songIds)) }
    }

    suspend fun writeSnapshot(snapshot: PlaybackSnapshot) =
        commit { HostApi.sessionSave(payload(snapshot), JsonNull) }

    suspend fun writeConfig(config: PlayerConfig) =
        commit { HostApi.sessionSave(JsonNull, payload(config)) }

    suspend fun writeSession(snapshot: PlaybackSnapshot, config: PlayerConfig) =
        commit { HostApi.sessionSave(payload(snapshot), payload(config)) }
}
