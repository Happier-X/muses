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

    private suspend fun captureEntry(song: Song, fields: Set<String>?): RollbackEntry {
        val before = coverSnapshotStore?.let { readReviewFileRevision(song) }
        val snapshot = coverSnapshotStore?.let { fileWriter.captureSnapshot(song) }
        val image = snapshot?.tags?.cover
        val plan = HostApi.Write.checkSnapshot(before = before, after = before?.let { readReviewFileRevision(song) },
            fields = fields, known = snapshot?.coverKnown, bytes = image != null)
        plan.error?.let { error(it) }
        val key = when {
            plan.absent -> ""
            plan.save -> optional { coverSnapshotStore?.save(requireNotNull(image)) }
            else -> null
        }
        return HostApi.Write.writeEntry(song = song, tags = tagFields(snapshot?.tags), fields = fields, now = nowMs(), cover = key, snapshots = coverSnapshotStore != null)
    }

    private inline fun <T> optional(action: () -> T): T? = hostOptional { action() }

    private suspend fun commitLibrary(id: String, changes: ScrapeChanges, outcome: FileWriteOutcome): Boolean {
        if (!outcome.result.ok) return false
        return optional {
            val next = HostApi.Write.saveWritten(file = outcome.result, song = songRepository.getSong(id), changes = changes, written = outcome.coverWritten)
            next?.let { songRepository.upsert(it) } != null
        } == true
    }

    private fun coverPlan(changes: ScrapeChanges) = HostApi.Write.writePlanCover(
        uri = changes.coverUri,
        remote = changes.coverRemoteUrl,
        file = changes.coverUri?.let { java.io.File(it).isFile } == true,
    )

    private suspend fun fetchCoverBytes(plan: CoverRequest): ByteArray? = when {
        plan.local -> readLocalCoverBytes(plan.location)
        plan.network -> hostOptional { coverBytesFetcher?.fetch(plan.location) }
        else -> null
    }

    private fun label(row: ScrapeCandidate) = WriteLabel(row.songId, row.song.title, row.song.artist)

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
        for (index in HostApi.Write.selectedWrites(ids = candidates.map { it.songId }, checked = checkedIds)) {
            val candidate = candidates[index]
            var current: Song? = null
            var revision: String? = null
            val failed = hostAttempt({
                current = songRepository.getSong(candidate.songId)
                if (current != null && candidate.expectedFileRevision != null) revision = readReviewFileRevision(current)
                false
            }) { _ -> true }
            currentCoroutineContext().ensureActive()
            val failure = HostApi.Write.writeCheck(
                id = candidate.songId, failed = failed, song = current,
                expected = candidate.expectedFileRevision, revision = revision,
                original = payload(candidate.expectedFileRevision?.let { candidate.song })
            )
            if (failure != null) preparationFailures.add(failure)
            else checked.add(candidate.copy(song = requireNotNull(current)))
        }
        val batch = HostApi.Write.scheduleWrites(checked.map { it.song.sourceType })
        val journalId = batch.journal
        val entries = batch.snapshots.map { index ->
            val candidate = checked[index]
            captureEntry(candidate.song, (changesMap[candidate.songId] ?: ScrapeChanges()).changedFields())
        }
        val pendingJournal = RollbackJournal(1, journalId, entries)
        val previousJournal = if (entries.isEmpty()) null else journalStore.read().also { journalStore.write(pendingJournal) }
        val coverWrites = ConcurrentHashMap<String, Boolean>()

        suspend fun writeOne(candidate: ScrapeCandidate): WritebackResult {
            val changes = changesMap[candidate.songId] ?: ScrapeChanges()
            return hostAttempt({
                val outcome = writeSingleFile(candidate.song, changes, candidate.expectedFileRevision, reviewedCovers[candidate.songId])
                val fileResult = outcome.result
                if (fileResult.ok) {
                    coverWrites[candidate.songId] = outcome.coverWritten
                    invalidate(candidate.song)
                }
                val updated = commitLibrary(candidate.songId, changes, outcome)
                HostApi.Write.writePlanResultFile(id = candidate.songId, file = fileResult, updated = updated, written = outcome.coverWritten)
            }) { e ->
                HostApi.Write.writePlanResult(id = candidate.songId, exception = HostNotice.WriteFailed.detail(e))
            }
        }

        suspend fun finish(results: List<WritebackResult>?) {
            if (checked.isEmpty()) return
            val rows = HostApi.Write.writePlanJournal(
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
                batch.groups.flatMap { group ->
                    if (group.limit == 1) group.items.map { writeOne(checked[it]) }
                    else {
                        val permits = Semaphore(group.limit)
                        group.items.map { i -> async {
                            permits.withPermit {
                                currentCoroutineContext().ensureActive()
                                writeOne(checked[i])
                            }
                        } }.awaitAll()
                    }
                } + preparationFailures
            }
        } catch (e: CancellationException) {
            withContext(NonCancellable) { runCatching { finish(null) } }
            throw e
        }
        finish(results)
        optional {
            val fields = changesMap.mapValues { (_, c) -> c.copy(lyrics = c.lyrics?.let { "" }) }
            historySink(HostApi.Write.logWrites(timestamp = nowMs(), journalId = journalId, original = candidates.map(::label), prepared = checked.map(::label), results = results, changes = fields))
        }
        return ApplyResult(journalId, results)
    }

    private suspend fun writeSingleFile(
        song: Song,
        changes: ScrapeChanges,
        expectedRevision: String? = null,
        reviewedCover: ByteArray? = null,
    ): FileWriteOutcome {
        val plan = coverPlan(changes)
        val bytes = if (plan.requested) reviewedCover ?: fetchCoverBytes(plan) else null
        val ready = HostApi.Write.writeTags(changes = changes, requested = plan.requested, bytes = bytes?.size)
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
            hostAttempt({
                val song = songRepository.getSong(entry.songId) ?: return@map false
                val location = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }
                val plan = HostApi.Write.restoreEntry(song = song, entry = entry, location = location) ?: return@map false
                val bytes = plan.key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }
                    ?: fetchCoverBytes(coverPlan(plan.changes))
                val result = when {
                    !plan.write -> FileWriteResult(true)
                    expectedRevision != null -> fileWriter.writeReviewed(song, plan.changes, bytes, expectedRevision)
                    else -> fileWriter.write(song, plan.changes, bytes)
                }
                if (!result.ok) return@map false
                onFileSaved()
                invalidate(song)
                songRepository.upsert(plan.song)
                true
            }) { _ -> false }
        }
        val summary = HostApi.Write.writeSummary(confirmed = journal.entries.map { it.fileSaved }, reverted = restored)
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

    private suspend fun historicalEntry(journalId: String, songId: String): RollbackEntry {
        val history = journalStore.readHistory()
        val i = HostApi.Write.locateJournal(journals = history.map { it.journalId }, journalId = journalId)
        return history.getOrNull(i)?.entries?.singleOrNull { it.songId == songId }
            ?: HostNotice.HistoryMissing.fail()
    }

    suspend fun previewHistoricalEntry(journalId: String, songId: String): HistoryPreview {
        val entry = historicalEntry(journalId, songId)
        val song = songRepository.getSong(songId) ?: HostNotice.SongRemoved.fail()
        val before = readReviewFileRevision(song)
        val tags = tagFields(fileWriter.captureSnapshot(song)?.tags)
        val uri = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }
        val decision = HostApi.Write.previewEntry(journalId = journalId, entry = entry, song = song, before = before, after = readReviewFileRevision(song), tags = tags, uri = uri)
        return decision.preview ?: error(requireNotNull(decision.error))
    }

    suspend fun restoreHistoricalEntry(preview: HistoryPreview): RevertResult = withExclusiveOperation {
        val selected = historicalEntry(preview.journalId, preview.entry.songId)
        val current = songRepository.getSong(selected.songId) ?: HostNotice.SongRemoved.fail()
        val revision = readReviewFileRevision(current)
        fun validate(audit: RollbackEntry? = null) = HostApi.Write.auditEntry(same = selected == preview.entry, entry = selected,
            current = current == preview.current, revision = revision, expected = preview.revision, audit = audit).also { result ->
            result.error?.let { error(it) }
        }
        validate().key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }
        val audit = requireNotNull(validate(captureEntry(current, selected.changedFields)).audit)
        val auditEntry = audit.entries.single()
        check(readReviewFileRevision(current) == preview.revision) { HostNotice.SnapshotChanged.text }
        val previous = journalStore.read()
        journalStore.write(audit)
        var saved = false
        try {
            currentCoroutineContext().ensureActive()
            // 单曲历史恢复的写入、结果接收与新记录确认一起完成，避免取消丢失已保存状态。
            val result = withContext(NonCancellable) {
                revertJournal(preview.journalId, RollbackJournal(1, preview.journalId, listOf(selected)), preview.revision) {
                    saved = true
                    check(journalStore.replaceIfUnchanged(audit, audit.copy(entries = listOf(auditEntry.copy(fileSaved = true))))) {
                        HostNotice.UndoIncomplete.text
                    }
                }
            }
            result
        } finally {
            if (!saved) withContext(NonCancellable) { journalStore.replaceIfUnchanged(audit, previous) }
        }
    }

    suspend fun discardRollbackJournal(journalId: String): Boolean = withExclusiveOperation {
        journalStore.clearIfMatches(journalId)
    }
    /** 读取当前回滚 journal（UI 显示用） */
    suspend fun getCurrentRollbackJournal(): RollbackJournal? = journalStore.read()

    /** revertScrapeJournal 返回值（Web：{ reverted }） */

    private fun invalidate(song: Song) {
        hostAttempt({ audioTagCacheInvalidator?.invoke(song.path) }) { _ -> /* 文件已提交，缓存失效失败不影响曲库写入。 */ }
    }
}

/** 其他页面有写回或恢复在进行，本次未启动且可稍后重试。 */
class WritebackInProgressException : IllegalStateException(HostNotice.WriteBusy.text)

private fun ScrapeChanges.changedFields(): Set<String> = HostApi.Library.recordsFields(changes = this@changedFields)

internal fun Long.isoUtc(): String = HostApi.Library.recordsUtc(timestamp = this@isoUtc)
