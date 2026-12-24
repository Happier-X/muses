package com.muses.player.feature.scrape
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.*
import com.muses.player.core.scrape.editmeta.*
import java.security.MessageDigest
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.Json

/** 候选与人工决定一同落盘，恢复时不重新搜索，也不会自动写回。 */
internal fun ReviewDraft.restore(song: Song, nextId: String?, currentRevision: String?) =
    HostApi.draftDoc(doc, song, draftBaseline(song), currentRevision, nextId)

internal fun draftBaseline(song: Song): String = MessageDigest.getInstance("SHA-256")
    .digest(song.toString().toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }

internal fun reviewDraft(s: ScrapeReviewState.Review, input: ReviewKeyword, sources: ScrapeSearchSources,
    fileRevision: String?, baseline: String) = HostApi.draft(s, input, sources, baseline, fileRevision)

/** 单一顺序队列独立于页面生命周期，防止退出页面丢写或旧保存复活已清理的草稿。 */
class ScrapeReviewDraftStore(
    private val dataStore: DataStore<Preferences>,
    scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO),
) {
    private val json = Json { ignoreUnknownKeys = true }
    private val operations = Channel<suspend () -> Unit>(Channel.UNLIMITED)
    private var failedWrites = emptySet<String>()
    init {
        scope.launch {
            for (operation in operations) operation()
        }
    }

    internal suspend fun load(songId: String): ReviewDraft? {
        val result = CompletableDeferred<ReviewDraft?>()
        operations.send {
            try {
                val raw = dataStore.data.first()[key(songId)]
                result.complete(raw?.let { HostApi.readDraft(json.parseToJsonElement(it).jsonObject) })
            } catch (e: CancellationException) { result.cancel(e); throw e }
            catch (e: Exception) { result.completeExceptionally(e) }
        }
        return result.await()
    }

    internal fun save(draft: ReviewDraft) = write(draft.songId) { draft.doc.toString() }

    fun clear(songId: String) = write(songId) { null }

    internal suspend fun awaitPendingWrites(songId: String): Boolean {
        val result = CompletableDeferred<Boolean>()
        operations.send { result.complete(songId !in failedWrites) }
        return result.await()
    }

    private fun write(songId: String, content: () -> String?) {
        operations.trySend {
            val success = try {
                val raw = content()
                val target = key(songId, raw?.encodeToByteArray()?.size ?: 0)
                dataStore.edit { if (raw == null) it.remove(target) else it[target] = raw }
                true
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) { false }
            failedWrites = try {
                HostApi.journalPlanDraftResult(
                    failed = failedWrites,
                    id = songId,
                    ok = success,
                )
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // 状态同步失败时保留队列，后续写入仍可重试。
                failedWrites + songId
            }
        }
    }

    private fun key(songId: String, size: Int = 0) = stringPreferencesKey(requireNotNull(HostApi.journalPlanDraft(id = songId, size = size)) { "审核草稿过大，未保存" })
}
