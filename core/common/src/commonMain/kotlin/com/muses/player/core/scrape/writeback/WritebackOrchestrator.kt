package com.muses.player.core.scrape.writeback
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

import com.muses.player.core.data.repository.SongRepository
import com.muses.player.core.model.Song
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.RollbackEntry
import com.muses.player.core.model.scrape.RollbackJournal
import com.muses.player.core.model.scrape.ScrapeCandidate
import com.muses.player.core.model.scrape.ScrapeChanges
import com.muses.player.core.model.scrape.ScrapeHistoryEntry
import com.muses.player.core.model.scrape.WritebackResult
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit

/**
 * 刮削写回编排 + 回滚 journal（规格书 = src/features/scrape/writeback.ts，五步流程逐一对齐）：
 *
 * 1. 写前快照旧值到回滚 journal（上限 200 条）
 * 2. 写文件（本地并行 / WebDAV 串行）
 * 3. 文件保存核验成功后写库，失败不覆盖已保存标签
 * 4. 逐行返回成功/失败状态（success / file-failed / failed）
 * 5. 恢复同样先写文件，保存成功后同步曲库
 *
 * W3 上收 commonMain（任务 09-05-scrape-kmp R4）：三仓库依赖直连 commonMain
 * SongRepository；文件写入经 [AudioTagFileWriter]（TagPort 收口）。
 */
class WritebackOrchestrator(
    private val songRepository: SongRepository,
    private val journalStore: RollbackJournalStore,
    private val fileWriter: AudioTagFileWriter,
    /** 远程封面字节获取；null = 不内嵌远程封面 */
    private val coverBytesFetcher: CoverBytesFetcher? = null,
    /**
     * 历史落库旁路（S4 ScrapeHistoryStore 接线）；失败不影响写回主流程。
     * 默认空实现 = Web recordHistory 的 try/catch 吞错语义。
     */
    private val historySink: suspend (List<ScrapeHistoryEntry>) -> Unit = { },
    /** 时钟注入（测试用） */
    private val nowMs: () -> Long = System::currentTimeMillis,
    /** 音频标签缓存失效器（写文件成功后清除 AudioTagReader 缓存，避免下次播放读旧缓存） */
    private val audioTagCacheInvalidator: ((String) -> Unit)? = null,
    private val readReviewFileRevision: suspend (Song) -> String? = ::readLocalAudioRevision,
    private val coverSnapshotStore: CoverSnapshotStore? = null,
) {

    // 各页面共用同一编排器；整次操作互斥，避免文件、曲库与单条撤销记录交错。
    private val operationMutex = Mutex()

    private suspend inline fun <T> withExclusiveOperation(block: () -> T): T {
        if (!operationMutex.tryLock()) throw WritebackInProgressException()
        try {
            return block()
        } finally {
            operationMutex.unlock()
        }
    }

    private fun tagFields(tags: com.muses.player.core.scrape.ports.TagPortTags?) =
        payload(tags?.let { mapOf("title" to it.title, "artist" to it.artist, "album" to it.album, "lyrics" to it.lyrics) })

    private fun snapshotSong(song: Song, tags: com.muses.player.core.scrape.ports.TagPortTags?) =
        HostApi.writeSnapshot(song, tagFields(tags))

    private suspend fun captureEntry(song: Song, fields: Set<String>?): RollbackEntry {
        val revision = if (coverSnapshotStore != null) readReviewFileRevision(song) else null
        val captured = if (coverSnapshotStore != null) fileWriter.captureSnapshot(song) else null
        if (revision != null && readReviewFileRevision(song) != revision) error("建立历史快照期间文件已变化，请重新审核")
        val tags = captured?.tags
        val cover = if (fields == null || "cover" in fields) {
            if (captured?.coverKnown == true) {
                if (tags?.cover == null) "" else try { coverSnapshotStore?.save(tags.cover) }
                catch (e: CancellationException) { throw e } catch (_: Exception) { null }
            } else null
        } else null
        return HostApi.writeEntry(song, tagFields(tags), fields, nowMs(), cover, coverSnapshotStore != null)
    }

    // ── 步骤 3：写库 ─────────────────────────────────────

    /** 已保存文件的标签同步到曲库；返回库是否更新。 */
    private suspend fun updateSongInLibrary(
        songId: String,
        changes: ScrapeChanges,
        fileOk: Boolean,
        coverWritten: Boolean,
    ): Boolean {
        // 曲库只缓存已保存的文件标签；候选与待上传数据由各自队列保存。
        if (!fileOk) return false

        val song = songRepository.getSong(songId) ?: return false
        songRepository.upsert(HostApi.recordsUpdate(
            song = song,
            changes = changes,
            written = coverWritten,
        ))
        return true
    }

    // ── 远程封面内嵌（ensureLocalCover 语义）─────────────

    private fun coverPlan(changes: ScrapeChanges) = HostApi.writePlanCover(
        uri = changes.coverUri,
        remote = changes.coverRemoteUrl,
        file = changes.coverUri?.let { java.io.File(it).isFile } == true,
    )

    private suspend fun fetchCoverBytes(plan: CoverRequest): ByteArray? = when {
        plan.local -> readLocalCoverBytes(plan.location)
        plan.network -> try { coverBytesFetcher?.fetch(plan.location) }
            catch (e: CancellationException) { throw e } catch (_: Exception) { null }
        else -> null
    }

    private fun buildHistoryEntries(
        candidates: List<ScrapeCandidate>,
        results: List<WritebackResult>,
        changesMap: Map<String, ScrapeChanges>,
        journalId: String,
    ): List<ScrapeHistoryEntry> {
        return HostApi.writeLog(
            timestamp = nowMs(), journalId = journalId, songs = buildJsonObject {
                candidates.forEach { putJsonObject(it.songId) { put("title", it.song.title); put("artist", it.song.artist) } }
            }, results = results,
            changes = payload(changesMap.mapValues { (_, c) -> c.copy(lyrics = c.lyrics?.let { "" }) })
        )
    }

    suspend fun applyScrapeChanges(
        candidates: List<ScrapeCandidate>,
        checkedIds: Set<String>,
        changesMap: Map<String, ScrapeChanges>,
        reviewedCovers: Map<String, ByteArray> = emptyMap(),
    ): ApplyResult = withExclusiveOperation {
        applyChanges(candidates, checkedIds, changesMap, reviewedCovers)
    }

    private suspend fun applyChanges(
        candidates: List<ScrapeCandidate>,
        checkedIds: Set<String>,
        changesMap: Map<String, ScrapeChanges>,
        reviewedCovers: Map<String, ByteArray>,
    ): ApplyResult {
        // 审核页可能停留很久：当前曲库对象决定快照、来源及文件路径。
        val checked = mutableListOf<ScrapeCandidate>()
        val preparationFailures = mutableListOf<WritebackResult>()
        for (candidate in candidates.filter { it.songId in checkedIds }) {
            var current: Song? = null
            var revision: String? = null
            val failed = try {
                current = songRepository.getSong(candidate.songId)
                if (current != null && candidate.expectedFileRevision != null) revision = readReviewFileRevision(current)
                false
            } catch (e: CancellationException) { throw e } catch (_: Exception) { true }
            currentCoroutineContext().ensureActive()
            val failure = HostApi.writeCheck(
                id = candidate.songId, failed = failed, song = current,
                expected = candidate.expectedFileRevision, revision = revision,
                original = payload(candidate.expectedFileRevision?.let { candidate.song })
            )
            if (failure != null) preparationFailures.add(failure)
            else checked.add(candidate.copy(song = requireNotNull(current)))
        }
        val batch = HostApi.writeBatch(checked.map { it.song.sourceType })
        val journalId = batch.journal
        val entries = batch.snapshots.map { index ->
            val candidate = checked[index]
            captureEntry(candidate.song, (changesMap[candidate.songId] ?: ScrapeChanges()).changedFields())
        }
        val pendingJournal = RollbackJournal(1, journalId, entries)
        val previousJournal = if (entries.isEmpty()) null else journalStore.read().also { journalStore.write(pendingJournal) }
        val localPermits = Semaphore(batch.parallel)
        val coverWrites = ConcurrentHashMap<String, Boolean>()

        suspend fun writeOne(candidate: ScrapeCandidate): WritebackResult {
            val changes = changesMap[candidate.songId] ?: ScrapeChanges()
            return try {
                val outcome = writeSingleFile(candidate.song, changes, candidate.expectedFileRevision, reviewedCovers[candidate.songId])
                val fileResult = outcome.result
                if (fileResult.ok) {
                    coverWrites[candidate.songId] = outcome.coverWritten
                    invalidate(candidate.song)
                }
                val libraryUpdated = try {
                    updateSongInLibrary(candidate.songId, changes, fileResult.ok, outcome.coverWritten)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    false
                }

                HostApi.writePlanResultFile(
                    id = candidate.songId,
                    file = fileResult,
                    updated = libraryUpdated,
                    written = outcome.coverWritten,
                )
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) {
                HostApi.writePlanResult(id = candidate.songId, exception = e.message ?: "写回失败")
            }
        }

        suspend fun finish(results: List<WritebackResult>?) {
            if (checked.isEmpty()) return
            val rows = HostApi.writePlanJournal(
                keys = entries.map { it.songId },
                covers = coverWrites.toMap(),
                cancelled = results == null,
                results = results,
            )
            if (rows == null) journalStore.replaceIfUnchanged(pendingJournal, previousJournal)
            else journalStore.write(pendingJournal.copy(entries = rows.map { row ->
                val entry = entries[row.index]
                row.written?.let { entry.copy(fileSaved = true, coverWritten = it) } ?: entry
            }))
        }

        val results = try {
            coroutineScope {
                val localResults = batch.local.map { index ->
                    async {
                        localPermits.withPermit {
                            currentCoroutineContext().ensureActive()
                            writeOne(checked[index])
                        }
                    }
                }.awaitAll()
                val webdavResults = batch.remote.map { writeOne(checked[it]) }
                localResults + webdavResults + preparationFailures
            }
        } catch (e: CancellationException) {
            // 取消仍传播，但不能把未写入的歌曲或未内嵌的封面作为已保存内容撤销。
            try {
                withContext(NonCancellable) {
                    if (checked.isNotEmpty()) {
                        finish(null)
                    }
                }
            } catch (_: Exception) { }
            throw e
        }
        finish(results)
        try {
            val currentById = checked.associateBy { it.songId }
            val historyCandidates = candidates.map { currentById[it.songId] ?: it }
            historySink(buildHistoryEntries(historyCandidates, results, changesMap, journalId))
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // 历史记录为旁路能力，失败静默
        }

        return ApplyResult(journalId = journalId, results = results)
    }

    /** coverWritten 表示文件中封面状态已按本次请求落地（含显式清空）。 */

    /**
     * 单曲文件写入（含封面字节获取）。
     * 内嵌封面失败只跳过封面：文本标签照常保存并上传，封面保留展示地址待后续重刮
     * （对齐 ensureLocalCover「失败返回 null 跳过内嵌，不阻断写回」语义）；
     * 显式清空封面（coverUri = ""）不依赖封面字节，照常写入。
     */
    private suspend fun writeSingleFile(
        song: Song,
        changes: ScrapeChanges,
        expectedRevision: String? = null,
        reviewedCover: ByteArray? = null,
    ): FileWriteOutcome {
        val plan = coverPlan(changes)
        val bytes = if (plan.requested) reviewedCover ?: fetchCoverBytes(plan) else null
        val ready = HostApi.writeTags(changes, plan.requested, bytes?.size)
        val cover = bytes.takeIf { ready.embed }
        val result = if (expectedRevision == null) fileWriter.write(song, ready.changes, cover)
            else fileWriter.writeReviewed(song, ready.changes, cover, expectedRevision)
        return FileWriteOutcome(result, ready.written)
    }

    // ── 撤销 ─────────────────────────────────────────────

    /**
     * 恢复：先写回旧标签并核验，再同步数据库；失败条目保留以便重试。
     * journalId 不匹配当前 journal → 不动作（对齐 revertScrapeJournal 防御）。
     */
    suspend fun revertScrapeJournal(journalId: String): RevertResult = withExclusiveOperation {
        revertJournal(journalId)
    }

    private suspend fun revertJournal(journalId: String, historical: RollbackJournal? = null,
        expectedRevision: String? = null, onFileSaved: suspend () -> Unit = {}): RevertResult {
        val journal = historical ?: journalStore.read()
        if (journal == null || journal.journalId != journalId) {
            return RevertResult(reverted = 0)
        }

        val restored = journal.entries.map { entry ->
            if (!entry.fileSaved) return@map false
            try {
                val song = songRepository.getSong(entry.songId) ?: return@map false
                val location = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }
                val plan = HostApi.writeRevert(song, entry, location) ?: return@map false
                val bytes = plan.key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }
                    ?: fetchCoverBytes(coverPlan(plan.changes))
                val result = when {
                    plan.changes == ScrapeChanges() -> FileWriteResult(true)
                    expectedRevision != null -> fileWriter.writeReviewed(song, plan.changes, bytes, expectedRevision)
                    else -> fileWriter.write(song, plan.changes, bytes)
                }
                if (!result.ok) return@map false
                onFileSaved()
                invalidate(song)
                songRepository.upsert(plan.song)
                true
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) { false }
        }
        val summary = HostApi.writeSummary(journal.entries.map { it.fileSaved }, restored)
        if (historical == null) {
            val remaining = summary.remaining.map(journal.entries::get)
            journalStore.replaceIfUnchanged(journal, journal.copy(entries = remaining).takeIf { remaining.isNotEmpty() })
        }
        return summary.result
    }

    /** 历史预览携带当前版本，防止弹窗停留期间文件或曲库变化。 */

    suspend fun getRollbackHistory(): List<RollbackJournal> = journalStore.readHistory()

    suspend fun readHistoricalCover(preview: HistoryPreview): ByteArray? {
        val key = preview.entry.coverSnapshot?.takeIf { it.isNotEmpty() } ?: return null
        return coverSnapshotStore?.read(key)
    }

    suspend fun previewHistoricalEntry(journalId: String, songId: String): HistoryPreview {
        val entry = journalStore.readHistory().firstOrNull { it.journalId == journalId }?.entries?.singleOrNull { it.songId == songId }
            ?: error("历史记录已不存在，请刷新")
        val song = songRepository.getSong(songId) ?: error("歌曲已不在曲库中")
        val revision = readReviewFileRevision(song)
        val actual = fileWriter.captureSnapshot(song)?.tags
        val currentValues = snapshotSong(song, actual)
        check(readReviewFileRevision(song) == revision) { "预览期间文件已变化，请重试" }
        return HistoryPreview(journalId, entry, song, revision, currentValues,
            entry.coverSnapshot?.takeIf { it.isNotEmpty() }?.let { coverSnapshotStore?.location(it) })
    }

    /** 恢复单曲历史保留原历史，并将恢复前的实际标签保存为新的可撤销版本。 */
    suspend fun restoreHistoricalEntry(preview: HistoryPreview): RevertResult = withExclusiveOperation {
        val selected = journalStore.readHistory().firstOrNull { it.journalId == preview.journalId }?.entries
            ?.singleOrNull { it.songId == preview.entry.songId } ?: error("历史记录已不存在，请刷新")
        val current = songRepository.getSong(selected.songId) ?: error("歌曲已不在曲库中")
        val revision = readReviewFileRevision(current)
        fun validate(audit: RollbackEntry? = null): String {
            val decision = HostApi.writePlanHistory(
                same = selected == preview.entry,
                entry = selected,
                current = current == preview.current,
                revision = revision,
                expected = preview.revision,
                audit = audit,
            )
            decision["error"]?.let { error(it.jsonPrimitive.content) }
            return decision.getValue("key").jsonPrimitive.content
        }
        validate().takeIf { it.isNotEmpty() }?.let { requireNotNull(coverSnapshotStore).read(it) }
        val auditEntry = captureEntry(current, selected.changedFields).copy(coverWritten = selected.coverWritten)
        validate(auditEntry)
        check(readReviewFileRevision(current) == preview.revision) { "建立快照期间文件已变化，请重新预览" }
        val previous = journalStore.read()
        val audit = RollbackJournal(1, "journal-${UUID.randomUUID()}", listOf(auditEntry))
        journalStore.write(audit)
        var saved = false
        try {
            currentCoroutineContext().ensureActive()
            // 单曲历史恢复的写入、结果接收与新记录确认一起完成，避免取消丢失已保存状态。
            val result = withContext(NonCancellable) {
                revertJournal(preview.journalId, RollbackJournal(1, preview.journalId, listOf(selected)), preview.revision) {
                    saved = true
                    check(journalStore.replaceIfUnchanged(audit, audit.copy(entries = listOf(auditEntry.copy(fileSaved = true))))) {
                        "恢复已保存，但撤销记录发生变化，请核对历史"
                    }
                }
            }
            if (!saved) journalStore.replaceIfUnchanged(audit, previous)
            result
        } catch (e: CancellationException) {
            if (!saved) withContext(NonCancellable) { journalStore.replaceIfUnchanged(audit, previous) }
            throw e
        }
        catch (e: Exception) {
            if (!saved) journalStore.replaceIfUnchanged(audit, previous)
            throw e
        }
    }

    /**
     * 放弃撤销记录：记录已无法恢复（例如歌曲已从曲库删除）时收尾。
     * journalId 不匹配当前记录 → 不动作，避免清掉之后新产生的记录。
     */
    suspend fun discardRollbackJournal(journalId: String): Boolean = withExclusiveOperation {
        journalStore.clearIfMatches(journalId)
    }
    /** 读取当前回滚 journal（UI 显示用） */
    suspend fun getCurrentRollbackJournal(): RollbackJournal? = journalStore.read()

    /** revertScrapeJournal 返回值（Web：{ reverted }） */

    private fun invalidate(song: Song) {
        try { audioTagCacheInvalidator?.invoke(song.path) }
        catch (e: CancellationException) { throw e }
        catch (_: Exception) { /* 文件已提交，缓存失效失败不影响曲库写入。 */ }
    }
}

/** 其他页面有写回或恢复在进行，本次未启动且可稍后重试。 */
class WritebackInProgressException : IllegalStateException("正在写回或恢复标签，请等待完成后重试")

private fun ScrapeChanges.changedFields(): Set<String> = HostApi.recordsFields(changes = this@changedFields)

internal fun Long.isoUtc(): String = HostApi.recordsUtc(timestamp = this@isoUtc)
