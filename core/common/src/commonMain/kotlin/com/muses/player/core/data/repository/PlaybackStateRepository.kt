package com.muses.player.core.data.repository

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.Song
import com.muses.player.core.model.playback.PlayerConfig
import com.muses.player.core.model.playback.RecentPlayEntry
import com.muses.player.core.scrape.*
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.*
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
    suspend fun readSnapshot(): PlaybackSnapshot? =
        HostApi.sessionRead(dataStore.data.first()[SNAPSHOT_KEY])

    suspend fun readConfig(): PlayerConfig =
        HostApi.sessionConfig(dataStore.data.first()[CONFIG_KEY]) ?: PlayerConfig()

    suspend fun clearSnapshot() {
        dataStore.edit { it.remove(SNAPSHOT_KEY) }
    }

    private suspend fun commit(plan: (Preferences) -> JsonObject?) {
        dataStore.edit { prefs ->
            val patch = plan(prefs) ?: return@edit
            if ("clear" in patch) prefs.remove(SNAPSHOT_KEY)
            patch["snapshot"]?.let { prefs[SNAPSHOT_KEY] = it.toString() }
            patch["config"]?.let { prefs[CONFIG_KEY] = it.toString() }
        }
    }

    suspend fun removeSongs(songIds: Set<String>) {
        if (songIds.isNotEmpty()) commit { HostApi.sessionRemove(it[SNAPSHOT_KEY], songIds) }
    }

    suspend fun writeSnapshot(snapshot: PlaybackSnapshot) =
        commit { HostApi.sessionSave(snapshot, null) }

    suspend fun writeConfig(config: PlayerConfig) =
        commit { HostApi.sessionSave(null, config) }

    suspend fun writeSession(snapshot: PlaybackSnapshot, config: PlayerConfig) =
        commit { HostApi.sessionSave(snapshot, config) }
}

/** 新快照优先；旧版仅 ID 快照从播放历史补救已播放过的在线歌曲。 */
fun PlaybackSnapshot.restoreOnlineSongs(recent: List<RecentPlayEntry> = emptyList()): List<Song> {
    return HostApi.listeningFlowRestore(
        queued = items.map { it.songId },
        saved = onlineSongs,
        recent = recent,
    )
}
