package main

// 宿主控制器由 Go 按模块生成，测试仍覆盖同一公开接口。
var hostSources = map[string]map[string]string{
	"core": {
		"WritebackOrchestrator": "package com.muses.player.core.scrape.writeback\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.RollbackEntry\n" +
			"import com.muses.player.core.model.scrape.RollbackJournal\n" +
			"import com.muses.player.core.model.scrape.ScrapeCandidate\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.model.scrape.ScrapeHistoryEntry\n" +
			"import com.muses.player.core.model.scrape.WritebackResult\n" +
			"import java.util.concurrent.ConcurrentHashMap\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.awaitAll\n" +
			"import kotlinx.coroutines.coroutineScope\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.Semaphore\n" +
			"import kotlinx.coroutines.sync.withPermit\n" +
			"\n" +
			"/**\n" +
			" * 刮削写回编排 + 回滚 journal（规格书 = src/features/scrape/writeback.ts，五步流程逐一对齐）：\n" +
			" *\n" +
			" * 1. 写前快照旧值到回滚 journal（上限 200 条）\n" +
			" * 2. 写文件（本地并行 / WebDAV 串行）\n" +
			" * 3. 文件保存核验成功后写库，失败不覆盖已保存标签\n" +
			" * 4. 逐行返回成功/失败状态（success / file-failed / failed）\n" +
			" * 5. 恢复同样先写文件，保存成功后同步曲库\n" +
			" *\n" +
			" * W3 上收 commonMain（任务 09-05-scrape-kmp R4）：三仓库依赖直连 commonMain\n" +
			" * SongRepository；文件写入经 [AudioTagFileWriter]（TagPort 收口）。\n" +
			" */\n" +
			"class WritebackOrchestrator(\n" +
			"    private val songRepository: SongRepository,\n" +
			"    private val journalStore: RollbackJournalStore,\n" +
			"    private val fileWriter: AudioTagFileWriter,\n" +
			"    /** 远程封面字节获取；null = 不内嵌远程封面 */\n" +
			"    private val coverBytesFetcher: CoverBytesFetcher? = null,\n" +
			"    /**\n" +
			"     * 历史落库旁路（S4 ScrapeHistoryStore 接线）；失败不影响写回主流程。\n" +
			"     * 默认空实现 = Web recordHistory 的 try/catch 吞错语义。\n" +
			"     */\n" +
			"    private val historySink: suspend (List<ScrapeHistoryEntry>) -> Unit = { },\n" +
			"    /** 时钟注入（测试用） */\n" +
			"    private val nowMs: () -> Long = System::currentTimeMillis,\n" +
			"    /** 音频标签缓存失效器（写文件成功后清除 AudioTagReader 缓存，避免下次播放读旧缓存） */\n" +
			"    private val audioTagCacheInvalidator: ((String) -> Unit)? = null,\n" +
			"    private val readReviewFileRevision: suspend (Song) -> String? = ::readLocalAudioRevision,\n" +
			"    private val coverSnapshotStore: CoverSnapshotStore? = null,\n" +
			") {\n" +
			"\n" +
			"    // 各页面共用同一编排器；整次操作互斥，避免文件、曲库与单条撤销记录交错。\n" +
			"    private val operationMutex = Mutex()\n" +
			"\n" +
			"    private suspend inline fun <T> withExclusiveOperation(block: () -> T): T {\n" +
			"        if (!operationMutex.tryLock()) throw WritebackInProgressException()\n" +
			"        try {\n" +
			"            return block()\n" +
			"        } finally {\n" +
			"            operationMutex.unlock()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun tagFields(tags: com.muses.player.core.scrape.ports.TagPortTags?) =\n" +
			"        payload(tags?.let { mapOf(\"title\" to it.title, \"artist\" to it.artist, \"album\" to it.album, \"lyrics\" to it.lyrics) })\n" +
			"\n" +
			"    private suspend fun captureEntry(song: Song, fields: Set<String>?): RollbackEntry {\n" +
			"        val before = coverSnapshotStore?.let { readReviewFileRevision(song) }\n" +
			"        val snapshot = coverSnapshotStore?.let { fileWriter.captureSnapshot(song) }\n" +
			"        val image = snapshot?.tags?.cover\n" +
			"        val plan = HostApi.Write.checkSnapshot(before = before, after = before?.let { readReviewFileRevision(song) },\n" +
			"            fields = fields, known = snapshot?.coverKnown, bytes = image != null)\n" +
			"        plan.error?.let { error(it) }\n" +
			"        val key = when {\n" +
			"            plan.absent -> \"\"\n" +
			"            plan.save -> optional { coverSnapshotStore?.save(requireNotNull(image)) }\n" +
			"            else -> null\n" +
			"        }\n" +
			"        return HostApi.Write.writeEntry(song = song, tags = tagFields(snapshot?.tags), fields = fields, now = nowMs(), cover = key, snapshots = coverSnapshotStore != null)\n" +
			"    }\n" +
			"\n" +
			"    private inline fun <T> optional(action: () -> T): T? = hostOptional { action() }\n" +
			"\n" +
			"    private suspend fun commitLibrary(id: String, changes: ScrapeChanges, outcome: FileWriteOutcome): Boolean {\n" +
			"        if (!outcome.result.ok) return false\n" +
			"        return optional {\n" +
			"            val next = HostApi.Write.saveWritten(file = outcome.result, song = songRepository.getSong(id), changes = changes, written = outcome.coverWritten)\n" +
			"            next?.let { songRepository.upsert(it) } != null\n" +
			"        } == true\n" +
			"    }\n" +
			"\n" +
			"    private fun coverPlan(changes: ScrapeChanges) = HostApi.Write.writePlanCover(\n" +
			"        uri = changes.coverUri,\n" +
			"        remote = changes.coverRemoteUrl,\n" +
			"        file = changes.coverUri?.let { java.io.File(it).isFile } == true,\n" +
			"    )\n" +
			"\n" +
			"    private suspend fun fetchCoverBytes(plan: CoverRequest): ByteArray? = when {\n" +
			"        plan.local -> readLocalCoverBytes(plan.location)\n" +
			"        plan.network -> hostOptional { coverBytesFetcher?.fetch(plan.location) }\n" +
			"        else -> null\n" +
			"    }\n" +
			"\n" +
			"    private fun label(row: ScrapeCandidate) = WriteLabel(row.songId, row.song.title, row.song.artist)\n" +
			"\n" +
			"    suspend fun applyScrapeChanges(\n" +
			"        candidates: List<ScrapeCandidate>,\n" +
			"        checkedIds: Set<String>,\n" +
			"        changesMap: Map<String, ScrapeChanges>,\n" +
			"        reviewedCovers: Map<String, ByteArray> = emptyMap(),\n" +
			"    ): ApplyResult = withExclusiveOperation {\n" +
			"        applyChanges(candidates, checkedIds, changesMap, reviewedCovers)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun applyChanges(\n" +
			"        candidates: List<ScrapeCandidate>,\n" +
			"        checkedIds: Set<String>,\n" +
			"        changesMap: Map<String, ScrapeChanges>,\n" +
			"        reviewedCovers: Map<String, ByteArray>,\n" +
			"    ): ApplyResult {\n" +
			"        // 审核页可能停留很久：当前曲库对象决定快照、来源及文件路径。\n" +
			"        val checked = mutableListOf<ScrapeCandidate>()\n" +
			"        val preparationFailures = mutableListOf<WritebackResult>()\n" +
			"        for (index in HostApi.Write.selectedWrites(ids = candidates.map { it.songId }, checked = checkedIds)) {\n" +
			"            val candidate = candidates[index]\n" +
			"            var current: Song? = null\n" +
			"            var revision: String? = null\n" +
			"            val failed = hostAttempt({\n" +
			"                current = songRepository.getSong(candidate.songId)\n" +
			"                if (current != null && candidate.expectedFileRevision != null) revision = readReviewFileRevision(current)\n" +
			"                false\n" +
			"            }) { _ -> true }\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            val failure = HostApi.Write.writeCheck(\n" +
			"                id = candidate.songId, failed = failed, song = current,\n" +
			"                expected = candidate.expectedFileRevision, revision = revision,\n" +
			"                original = payload(candidate.expectedFileRevision?.let { candidate.song })\n" +
			"            )\n" +
			"            if (failure != null) preparationFailures.add(failure)\n" +
			"            else checked.add(candidate.copy(song = requireNotNull(current)))\n" +
			"        }\n" +
			"        val batch = HostApi.Write.scheduleWrites(checked.map { it.song.sourceType })\n" +
			"        val journalId = batch.journal\n" +
			"        val entries = batch.snapshots.map { index ->\n" +
			"            val candidate = checked[index]\n" +
			"            captureEntry(candidate.song, (changesMap[candidate.songId] ?: ScrapeChanges()).changedFields())\n" +
			"        }\n" +
			"        val pendingJournal = RollbackJournal(1, journalId, entries)\n" +
			"        val previousJournal = if (entries.isEmpty()) null else journalStore.read().also { journalStore.write(pendingJournal) }\n" +
			"        val coverWrites = ConcurrentHashMap<String, Boolean>()\n" +
			"\n" +
			"        suspend fun writeOne(candidate: ScrapeCandidate): WritebackResult {\n" +
			"            val changes = changesMap[candidate.songId] ?: ScrapeChanges()\n" +
			"            return hostAttempt({\n" +
			"                val outcome = writeSingleFile(candidate.song, changes, candidate.expectedFileRevision, reviewedCovers[candidate.songId])\n" +
			"                val fileResult = outcome.result\n" +
			"                if (fileResult.ok) {\n" +
			"                    coverWrites[candidate.songId] = outcome.coverWritten\n" +
			"                    invalidate(candidate.song)\n" +
			"                }\n" +
			"                val updated = commitLibrary(candidate.songId, changes, outcome)\n" +
			"                HostApi.Write.writePlanResultFile(id = candidate.songId, file = fileResult, updated = updated, written = outcome.coverWritten)\n" +
			"            }) { e ->\n" +
			"                HostApi.Write.writePlanResult(id = candidate.songId, exception = HostNotice.WriteFailed.detail(e))\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"        suspend fun finish(results: List<WritebackResult>?) {\n" +
			"            if (checked.isEmpty()) return\n" +
			"            val rows = HostApi.Write.writePlanJournal(\n" +
			"                keys = entries.map { it.songId },\n" +
			"                covers = coverWrites.toMap(),\n" +
			"                cancelled = results == null,\n" +
			"                results = results,\n" +
			"            )\n" +
			"            if (rows == null) journalStore.replaceIfUnchanged(pendingJournal, previousJournal)\n" +
			"            else journalStore.write(pendingJournal.copy(entries = rows.map { row ->\n" +
			"                val entry = entries[row.index]\n" +
			"                row.written?.let { entry.copy(fileSaved = true, coverWritten = it) } ?: entry\n" +
			"            }))\n" +
			"        }\n" +
			"\n" +
			"        val results = try {\n" +
			"            coroutineScope {\n" +
			"                batch.groups.flatMap { group ->\n" +
			"                    if (group.limit == 1) group.items.map { writeOne(checked[it]) }\n" +
			"                    else {\n" +
			"                        val permits = Semaphore(group.limit)\n" +
			"                        group.items.map { i -> async {\n" +
			"                            permits.withPermit {\n" +
			"                                currentCoroutineContext().ensureActive()\n" +
			"                                writeOne(checked[i])\n" +
			"                            }\n" +
			"                        } }.awaitAll()\n" +
			"                    }\n" +
			"                } + preparationFailures\n" +
			"            }\n" +
			"        } catch (e: CancellationException) {\n" +
			"            withContext(NonCancellable) { runCatching { finish(null) } }\n" +
			"            throw e\n" +
			"        }\n" +
			"        finish(results)\n" +
			"        optional {\n" +
			"            val fields = changesMap.mapValues { (_, c) -> c.copy(lyrics = c.lyrics?.let { \"\" }) }\n" +
			"            historySink(HostApi.Write.logWrites(timestamp = nowMs(), journalId = journalId, original = candidates.map(::label), prepared = checked.map(::label), results = results, changes = fields))\n" +
			"        }\n" +
			"        return ApplyResult(journalId, results)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun writeSingleFile(\n" +
			"        song: Song,\n" +
			"        changes: ScrapeChanges,\n" +
			"        expectedRevision: String? = null,\n" +
			"        reviewedCover: ByteArray? = null,\n" +
			"    ): FileWriteOutcome {\n" +
			"        val plan = coverPlan(changes)\n" +
			"        val bytes = if (plan.requested) reviewedCover ?: fetchCoverBytes(plan) else null\n" +
			"        val ready = HostApi.Write.writeTags(changes = changes, requested = plan.requested, bytes = bytes?.size)\n" +
			"        val cover = bytes.takeIf { ready.embed }\n" +
			"        val result = if (expectedRevision == null) fileWriter.write(song, ready.changes, cover)\n" +
			"            else fileWriter.writeReviewed(song, ready.changes, cover, expectedRevision)\n" +
			"        return FileWriteOutcome(result, ready.written)\n" +
			"    }\n" +
			"\n" +
			"    // ── 撤销 ─────────────────────────────────────────────\n" +
			"\n" +
			"    /**\n" +
			"     * 恢复：先写回旧标签并核验，再同步数据库；失败条目保留以便重试。\n" +
			"     * journalId 不匹配当前 journal → 不动作（对齐 revertScrapeJournal 防御）。\n" +
			"     */\n" +
			"    suspend fun revertScrapeJournal(journalId: String): RevertResult = withExclusiveOperation {\n" +
			"        revertJournal(journalId)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun revertJournal(journalId: String, historical: RollbackJournal? = null,\n" +
			"        expectedRevision: String? = null, onFileSaved: suspend () -> Unit = {}): RevertResult {\n" +
			"        val journal = historical ?: journalStore.read()\n" +
			"        if (journal == null || journal.journalId != journalId) {\n" +
			"            return RevertResult(reverted = 0)\n" +
			"        }\n" +
			"\n" +
			"        val restored = journal.entries.map { entry ->\n" +
			"            if (!entry.fileSaved) return@map false\n" +
			"            hostAttempt({\n" +
			"                val song = songRepository.getSong(entry.songId) ?: return@map false\n" +
			"                val location = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }\n" +
			"                val plan = HostApi.Write.restoreEntry(song = song, entry = entry, location = location) ?: return@map false\n" +
			"                val bytes = plan.key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }\n" +
			"                    ?: fetchCoverBytes(coverPlan(plan.changes))\n" +
			"                val result = when {\n" +
			"                    !plan.write -> FileWriteResult(true)\n" +
			"                    expectedRevision != null -> fileWriter.writeReviewed(song, plan.changes, bytes, expectedRevision)\n" +
			"                    else -> fileWriter.write(song, plan.changes, bytes)\n" +
			"                }\n" +
			"                if (!result.ok) return@map false\n" +
			"                onFileSaved()\n" +
			"                invalidate(song)\n" +
			"                songRepository.upsert(plan.song)\n" +
			"                true\n" +
			"            }) { _ -> false }\n" +
			"        }\n" +
			"        val summary = HostApi.Write.writeSummary(confirmed = journal.entries.map { it.fileSaved }, reverted = restored)\n" +
			"        if (historical == null) {\n" +
			"            val remaining = summary.remaining.map(journal.entries::get)\n" +
			"            journalStore.replaceIfUnchanged(journal, journal.copy(entries = remaining).takeIf { remaining.isNotEmpty() })\n" +
			"        }\n" +
			"        return summary.result\n" +
			"    }\n" +
			"\n" +
			"    /** 历史预览携带当前版本，防止弹窗停留期间文件或曲库变化。 */\n" +
			"\n" +
			"    suspend fun getRollbackHistory(): List<RollbackJournal> = journalStore.readHistory()\n" +
			"\n" +
			"    suspend fun readHistoricalCover(preview: HistoryPreview): ByteArray? {\n" +
			"        val key = preview.entry.coverSnapshot?.takeIf { it.isNotEmpty() } ?: return null\n" +
			"        return coverSnapshotStore?.read(key)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun historicalEntry(journalId: String, songId: String): RollbackEntry {\n" +
			"        val history = journalStore.readHistory()\n" +
			"        val i = HostApi.Write.locateJournal(journals = history.map { it.journalId }, journalId = journalId)\n" +
			"        return history.getOrNull(i)?.entries?.singleOrNull { it.songId == songId }\n" +
			"            ?: HostNotice.HistoryMissing.fail()\n" +
			"    }\n" +
			"\n" +
			"    suspend fun previewHistoricalEntry(journalId: String, songId: String): HistoryPreview {\n" +
			"        val entry = historicalEntry(journalId, songId)\n" +
			"        val song = songRepository.getSong(songId) ?: HostNotice.SongRemoved.fail()\n" +
			"        val before = readReviewFileRevision(song)\n" +
			"        val tags = tagFields(fileWriter.captureSnapshot(song)?.tags)\n" +
			"        val uri = entry.coverSnapshot?.takeIf(String::isNotEmpty)?.let { coverSnapshotStore?.location(it) }\n" +
			"        val decision = HostApi.Write.previewEntry(journalId = journalId, entry = entry, song = song, before = before, after = readReviewFileRevision(song), tags = tags, uri = uri)\n" +
			"        return decision.preview ?: error(requireNotNull(decision.error))\n" +
			"    }\n" +
			"\n" +
			"    suspend fun restoreHistoricalEntry(preview: HistoryPreview): RevertResult = withExclusiveOperation {\n" +
			"        val selected = historicalEntry(preview.journalId, preview.entry.songId)\n" +
			"        val current = songRepository.getSong(selected.songId) ?: HostNotice.SongRemoved.fail()\n" +
			"        val revision = readReviewFileRevision(current)\n" +
			"        fun validate(audit: RollbackEntry? = null) = HostApi.Write.auditEntry(same = selected == preview.entry, entry = selected,\n" +
			"            current = current == preview.current, revision = revision, expected = preview.revision, audit = audit).also { result ->\n" +
			"            result.error?.let { error(it) }\n" +
			"        }\n" +
			"        validate().key?.takeIf(String::isNotEmpty)?.let { requireNotNull(coverSnapshotStore).read(it) }\n" +
			"        val audit = requireNotNull(validate(captureEntry(current, selected.changedFields)).audit)\n" +
			"        val auditEntry = audit.entries.single()\n" +
			"        check(readReviewFileRevision(current) == preview.revision) { HostNotice.SnapshotChanged.text }\n" +
			"        val previous = journalStore.read()\n" +
			"        journalStore.write(audit)\n" +
			"        var saved = false\n" +
			"        try {\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            // 单曲历史恢复的写入、结果接收与新记录确认一起完成，避免取消丢失已保存状态。\n" +
			"            val result = withContext(NonCancellable) {\n" +
			"                revertJournal(preview.journalId, RollbackJournal(1, preview.journalId, listOf(selected)), preview.revision) {\n" +
			"                    saved = true\n" +
			"                    check(journalStore.replaceIfUnchanged(audit, audit.copy(entries = listOf(auditEntry.copy(fileSaved = true))))) {\n" +
			"                        HostNotice.UndoIncomplete.text\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"            result\n" +
			"        } finally {\n" +
			"            if (!saved) withContext(NonCancellable) { journalStore.replaceIfUnchanged(audit, previous) }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun discardRollbackJournal(journalId: String): Boolean = withExclusiveOperation {\n" +
			"        journalStore.clearIfMatches(journalId)\n" +
			"    }\n" +
			"    /** 读取当前回滚 journal（UI 显示用） */\n" +
			"    suspend fun getCurrentRollbackJournal(): RollbackJournal? = journalStore.read()\n" +
			"\n" +
			"    /** revertScrapeJournal 返回值（Web：{ reverted }） */\n" +
			"\n" +
			"    private fun invalidate(song: Song) {\n" +
			"        hostAttempt({ audioTagCacheInvalidator?.invoke(song.path) }) { _ -> /* 文件已提交，缓存失效失败不影响曲库写入。 */ }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/** 其他页面有写回或恢复在进行，本次未启动且可稍后重试。 */\n" +
			"class WritebackInProgressException : IllegalStateException(HostNotice.WriteBusy.text)\n" +
			"\n" +
			"private fun ScrapeChanges.changedFields(): Set<String> = HostApi.Library.recordsFields(changes = this@changedFields)\n" +
			"\n" +
			"internal fun Long.isoUtc(): String = HostApi.Library.recordsUtc(timestamp = this@isoUtc)\n",
		"EditCloudMetaSearch": "package com.muses.player.core.scrape.editmeta\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.model.scrape.TextMetaHit\n" +
			"import com.muses.player.core.scrape.cover.CoverProvider\n" +
			"import com.muses.player.core.scrape.text.rankTextHits\n" +
			"import com.muses.player.core.network.ProviderHttpException\n" +
			"import com.muses.player.core.network.ProviderTimeoutException\n" +
			"import com.muses.player.core.network.providerFailureKind\n" +
			"import com.muses.player.core.network.captureProviderFailures\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.coroutineScope\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"\n" +
			"/**\n" +
			" * 编辑页强制云端搜索 + 多候选编排（规格书 = src/features/editMeta/searchEditCloudMeta.ts + types.ts）。\n" +
			" *\n" +
			" * 与播放静默 matchOnline* 分离：不读负缓存 / 不做 not-needed 早退 / 不做补空过滤。\n" +
			" * 不写库、不落盘、不碰播放状态。\n" +
			" *\n" +
			" * 歌词维度：按 PRD 边界，具体歌词 provider（含 AMLL 聚合库）由调用方通过\n" +
			" * [LyricsSearchPort] 注入；本类只负责编排（收集/去重/粗排/截断）。\n" +
			" */\n" +
			"\n" +
			"private fun sourceFailure(source: String, error: Exception) =\n" +
			"    EditSourceFailure(source, providerFailureKind(error), (error as? ProviderHttpException)?.status)\n" +
			"\n" +
			"/** 中止异常（Web AbortError 对应物） */\n" +
			"class EditSearchAbortedException : CancellationException(\"aborted\")\n" +
			"\n" +
			"class EditCloudMetaSearch(\n" +
			"    private val textProviders: List<com.muses.player.core.scrape.text.TextMetaProvider>,\n" +
			"    private val coverProviders: List<CoverProvider>,\n" +
			"    /**\n" +
			"     * 歌词 provider 全集（id → 端口）；平台过滤后参与。\n" +
			"     * AMLL 聚合库（TTML）应作为独立端口注入，始终参与、不随平台过滤。\n" +
			"     */\n" +
			"    private val lyricsPorts: List<LyricsSearchPort> = emptyList(),\n" +
			"    private val diagnosticCoverProbe: (suspend (String) -> Unit)? = null,\n" +
			") {\n" +
			"\n" +
			"    companion object {\n" +
			"        /** 审核页保留多个版本供人工选择。 */\n" +
			"        const val DEFAULT_MAX_CANDIDATES: Int = 50\n" +
			"        const val AMLL_PORT_ID: String = \"amll\"\n" +
			"    }\n" +
			"\n" +
			"    private fun ports(options: SearchOptions, target: SourceDiagnosticTarget? = null, retry: EditCloudMetaResult? = null) =\n" +
			"        HostApi.Search.searchPorts(\n" +
			"            options = options, target = payload(target),\n" +
			"            retry = payload(retry?.let { mapOf(\"TEXT\" to it.text.failedSources,\n" +
			"                \"COVER\" to it.cover.failedSources, \"LYRICS\" to it.lyrics.failedSources) }),\n" +
			"            ports = payload(mapOf(\"TEXT\" to textProviders.map { it.id.wire },\n" +
			"                \"COVER\" to coverProviders.map { it.id.wire }, \"LYRICS\" to lyricsPorts.map { it.id }))\n" +
			"        )\n" +
			"\n" +
			"    fun diagnosticTargets(options: SearchOptions = SearchOptions()) = ports(options).targets\n" +
			"\n" +
			"    private fun subset(plan: SearchPorts) = EditCloudMetaSearch(plan.text.map(textProviders::get),\n" +
			"        plan.cover.map(coverProviders::get), plan.lyrics.map(lyricsPorts::get))\n" +
			"\n" +
			"    suspend fun diagnose(\n" +
			"        query: EditCloudMetaQuery,\n" +
			"        options: SearchOptions = SearchOptions(),\n" +
			"        nowMs: () -> Long = { System.nanoTime() / 1_000_000 },\n" +
			"        onResult: (SourceDiagnosticResult) -> Unit,\n" +
			"    ) = kotlinx.coroutines.withContext(com.muses.player.core.network.ProviderDiagnosticContext) {\n" +
			"        require(query.title.isNotBlank() && query.songId.isNotBlank())\n" +
			"        for (target in diagnosticTargets(options)) {\n" +
			"            kotlinx.coroutines.currentCoroutineContext().ensureActive()\n" +
			"            val started = nowMs()\n" +
			"            var checkingImage = false\n" +
			"            fun report(result: EditCloudMetaResult? = null, error: EditSourceFailure? = null) =\n" +
			"                HostApi.Search.searchPlanDiagnostic(\n" +
			"                    target = target,\n" +
			"                    result = payload(result),\n" +
			"                    error = payload(error),\n" +
			"                    checked = checkingImage,\n" +
			"                )\n" +
			"            val row = hostAttempt({\n" +
			"                requestSource {\n" +
			"                    val engine = subset(ports(options, target))\n" +
			"                    val result = engine.search(query, SearchOptions(dimensions = setOf(target.dimension)))\n" +
			"                    diagnosticCoverProbe?.let { probe ->\n" +
			"                        result.cover.items.forEach {\n" +
			"                            checkingImage = true\n" +
			"                            probe(it.remoteUrl)\n" +
			"                        }\n" +
			"                    }\n" +
			"                    report(result)\n" +
			"                }\n" +
			"            }) { e -> report(error = sourceFailure(target.source, e)) }\n" +
			"            kotlinx.coroutines.currentCoroutineContext().ensureActive()\n" +
			"            onResult(row.copy(elapsedMs = (nowMs() - started).coerceAtLeast(0)))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private class SourceResponse<T>(val value: T)\n" +
			"\n" +
			"    /** 只折叠本次来源请求的超时，外层重搜取消仍正常传播。 */\n" +
			"    private suspend fun <T> requestSource(block: suspend () -> T): T {\n" +
			"        val response = withTimeoutOrNull(30_000L) { SourceResponse(captureProviderFailures(block)) }\n" +
			"            ?: throw ProviderTimeoutException()\n" +
			"        return response.value\n" +
			"    }\n" +
			"\n" +
			"    private fun <T> emptyDim(): EditDimResult<T> = EditDimResult(EditDimStatus.NO_MATCH, emptyList())\n" +
			"\n" +
			"    private suspend inline fun <P, reified T> collect(\n" +
			"        dimension: EditDimKey, providers: List<P>, limit: Int, signal: AbortSignal?, id: (P) -> String,\n" +
			"        finish: (List<T>) -> List<T> = { it }, fetch: suspend (P) -> List<T>,\n" +
			"    ): EditDimResult<T> {\n" +
			"        val items = linkedSetOf<T>()\n" +
			"        val urls = mutableSetOf<String>()\n" +
			"        val errors = mutableListOf<EditSourceFailure>()\n" +
			"        var aborted = false\n" +
			"        for (p in providers) {\n" +
			"            if (items.size >= limit) break\n" +
			"            try {\n" +
			"                if (signal?.isAborted() == true) throw EditSearchAbortedException()\n" +
			"                val hits = fetch(p)\n" +
			"                if (signal?.isAborted() == true) throw EditSearchAbortedException()\n" +
			"                hits.filterTo(items) { it !is EditCoverCandidate || urls.add(it.remoteUrl.lowercase()) }\n" +
			"            } catch (e: EditSearchAbortedException) {\n" +
			"                aborted = true\n" +
			"                break\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                errors += sourceFailure(id(p), e)\n" +
			"            }\n" +
			"        }\n" +
			"        val rows = finish(items.toList())\n" +
			"        return hostResult(HostApi.Search.discoverDimension(\n" +
			"            dimension = dimension.name,\n" +
			"            items = payload(rows),\n" +
			"            failures = payload(errors),\n" +
			"            aborted = aborted,\n" +
			"        ))\n" +
			"    }\n" +
			"\n" +
			"    private inline fun <reified T> hits(dim: EditDimKey, rows: List<T>, source: String? = null): List<T> =\n" +
			"        hostResult(HostApi.Search.searchPlanHits(dimension = dim.name, hits = payload(rows), provider = source))\n" +
			"\n" +
			"    suspend fun retryFailed(\n" +
			"        query: EditCloudMetaQuery,\n" +
			"        previous: EditCloudMetaResult,\n" +
			"        signal: AbortSignal? = null,\n" +
			"    ): EditCloudMetaResult {\n" +
			"        val retry = subset(ports(SearchOptions(), retry = previous)).search(query, signal = signal)\n" +
			"        return HostApi.Search.discoverMergePrevious(previous = previous, result = retry)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun search(\n" +
			"        query: EditCloudMetaQuery,\n" +
			"        options: SearchOptions = SearchOptions(),\n" +
			"        signal: AbortSignal? = null,\n" +
			"    ): EditCloudMetaResult {\n" +
			"        val q = HostApi.Search.discoverQuery(query = query) ?: return EditCloudMetaResult(emptyDim(), emptyDim(), emptyDim())\n" +
			"        val plan = ports(options)\n" +
			"        val tq = q.textQuery()\n" +
			"        val cq = q.coverQuery()\n" +
			"        return coroutineScope {\n" +
			"            val text = async {\n" +
			"                collect(EditDimKey.TEXT, plan.text.map(textProviders::get), Int.MAX_VALUE, signal, { it.id.wire },\n" +
			"                    { rows: List<TextMetaHit> -> rankTextHits(rows, tq, plan.limit) }) { provider ->\n" +
			"                    hits(EditDimKey.TEXT, requestSource { provider.searchCandidates(tq) }, provider.id.name)\n" +
			"                }\n" +
			"            }\n" +
			"            val cover = async {\n" +
			"                collect(EditDimKey.COVER, plan.cover.map(coverProviders::get), plan.limit, signal, { it.id.wire }) { provider ->\n" +
			"                    val url = requestSource { provider.searchCoverUrl(cq)?.takeIf(String::isNotBlank)\n" +
			"                        ?: q.album?.let { provider.searchCoverUrl(cq.copy(album = null)) } }\n" +
			"                    hits(EditDimKey.COVER, listOfNotNull(url?.let { EditCoverCandidate(it, provider.id) }))\n" +
			"                }\n" +
			"            }\n" +
			"            val lyrics = async {\n" +
			"                collect(EditDimKey.LYRICS, plan.lyrics.map(lyricsPorts::get), plan.limit, signal, { it.id }) { port ->\n" +
			"                    val hit = requestSource { port.searchLyrics(q)?.takeIf { it.text.isNotBlank() }\n" +
			"                        ?: q.album?.takeUnless { port.id == AMLL_PORT_ID }?.let { port.searchLyrics(q.copy(album = null)) } }\n" +
			"                    hits(EditDimKey.LYRICS, listOfNotNull(hit?.let { EditLyricsCandidate(it.text, it.format, port.id, it.translationText) }))\n" +
			"                }\n" +
			"            }\n" +
			"            val result = EditCloudMetaResult(text.await(), cover.await(), lyrics.await())\n" +
			"            if (signal?.isAborted() != true) result else HostApi.Search.discoverMerge(result = result, aborted = true)\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"SongFileWriters": "package com.muses.player.core.scrape.writeback\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostOptional\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"\n" +
			"import com.muses.player.core.data.repository.CredentialsRepository\n" +
			"import com.muses.player.core.data.repository.SourceRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.SourceType\n" +
			"import com.muses.player.core.model.scrape.FileWriteResult\n" +
			"import com.muses.player.core.model.scrape.ScrapeChanges\n" +
			"import com.muses.player.core.scrape.http.ScrapeHttp\n" +
			"import com.muses.player.core.scrape.ports.TagPort\n" +
			"import com.muses.player.core.webdav.WebDavClient\n" +
			"import java.io.File\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.withContext\n" +
			"\n" +
			"/** 默认实现：Ktor 二进制 GET（ScrapeHttp.getBytes，P2c 起经 CIO） */\n" +
			"class HttpCoverBytesFetcher(private val http: ScrapeHttp = ScrapeHttp()) : CoverBytesFetcher {\n" +
			"    override suspend fun fetch(remoteUrl: String): ByteArray? = hostOptional {\n" +
			"        http.getBytes(remoteUrl)\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"// ── WebDAV URL 构造（翻译 src/features/sources/webdav.ts）───────\n" +
			"\n" +
			"/**\n" +
			" * 本地写路径：直接对 song.path 指向的物理文件经 [TagPort] 写入。\n" +
			" * 文件不存在/格式不支持均由 TagPort 实现折叠为 write_failed 结果（对齐 file-failed 分类）。\n" +
			" *\n" +
			" * 保存方式优先「同目录临时文件 + 原子替换」，因为写标签失败时原文件零风险；\n" +
			" * 但安卓外部存储（/storage/emulated/0 下的 SAF 授权目录）不允许应用 rename 不是自己创建的文件，\n" +
			" * 原子替换会返回 EPERM，所以必须回退为对原文件原地覆盖写入。\n" +
			" */\n" +
			"class LocalAudioTagFileWriter(\n" +
			"    private val tagPort: TagPort,\n" +
			"    /** 原子替换实现；默认同目录 rename，单测可注入失败以覆盖外部存储回退路径 */\n" +
			"    private val atomicReplace: (File, File) -> Unit = { staged, original ->\n" +
			"        java.nio.file.Files.move(staged.toPath(), original.toPath(),\n" +
			"            java.nio.file.StandardCopyOption.ATOMIC_MOVE, java.nio.file.StandardCopyOption.REPLACE_EXISTING)\n" +
			"    },\n" +
			") : AudioTagFileWriter {\n" +
			"    override suspend fun captureSnapshot(song: Song) = withContext(Dispatchers.IO) {\n" +
			"        hostOptional {\n" +
			"            val file = if (song.path.startsWith(\"file:\", true)) File(java.net.URI(song.path)) else File(song.path)\n" +
			"            tagPort.readSnapshot(file)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =\n" +
			"        writeLocal(song, changes, coverBytes, null)\n" +
			"\n" +
			"    override suspend fun writeReviewed(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String): FileWriteResult =\n" +
			"        writeLocal(song, changes, coverBytes, expectedRevision)\n" +
			"\n" +
			"    private suspend fun writeLocal(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?, expectedRevision: String?): FileWriteResult =\n" +
			"        withContext(Dispatchers.IO) {\n" +
			"            val path = if (song.path.startsWith(\"file:\", true)) File(java.net.URI(song.path)).path else song.path\n" +
			"            val original = File(path).canonicalFile\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            val plan = HostApi.Write.tagStage(file = original.path, expected = expectedRevision)\n" +
			"            plan.failure?.let { return@withContext it }\n" +
			"            val staged = File(requireNotNull(plan.path))\n" +
			"            try {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                val result = tagPort.writeAndVerify(staged, changes, coverBytes)\n" +
			"                if (!result.ok) return@withContext result\n" +
			"                fun guard(fallback: Boolean) = HostApi.Write.tagReplacement(file = original.path, staged = staged.path, expected = plan.revision, fallback = fallback)\n" +
			"                guard(false)?.let { return@withContext it }\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                hostAttempt({ atomicReplace(staged, original) }) { _ -> guard(true)?.let { return@withContext it } }\n" +
			"                tagPort.verifyTags(original, changes, coverBytes)\n" +
			"            } catch (e: CancellationException) { throw e }\n" +
			"            catch (e: Exception) { HostApi.Write.tagFailure(kind = \"local\", message = e.message) }\n" +
			"            finally { staged.delete() }\n" +
			"        }\n" +
			"}\n" +
			"\n" +
			"suspend fun matchesReviewedAudioCopy(file: File, expectedRevision: String): Boolean {\n" +
			"    currentCoroutineContext().ensureActive()\n" +
			"    return HostApi.Storage.fileRevisionCopy(file = file.canonicalPath, expected = expectedRevision) == true\n" +
			"}\n" +
			"\n" +
			"suspend fun readLocalAudioRevision(song: Song): String? = withContext(Dispatchers.IO) {\n" +
			"    if (song.sourceType != SourceType.LOCAL || song.path.startsWith(\"content:\", true)) return@withContext null\n" +
			"    hostOptional {\n" +
			"        val file = if (song.path.startsWith(\"file:\", true)) File(java.net.URI(song.path)) else File(song.path)\n" +
			"        if (!file.isFile) return@withContext null\n" +
			"        HostApi.Storage.fileRevision(file.canonicalPath)\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/** 乐观检查只覆盖当前保存过程，不能代替跨进程的条件替换或审核时的版本快照。 */\n" +
			"class WebDavAudioTagFileWriter(\n" +
			"    private val sourceRepository: SourceRepository,\n" +
			"    private val credentialsRepository: CredentialsRepository,\n" +
			"    /** 提供可用的 WebDAV 客户端（单例复用；串行写回下 authenticate 切换安全） */\n" +
			"    private val webDavClientFactory: suspend () -> WebDavClient,\n" +
			"    /** 标签写入端口（jaudiotagger 双端实现） */\n" +
			"    private val tagPort: TagPort,\n" +
			"    /** 下载临时目录（cache 目录，由装配方提供） */\n" +
			"    private val tempDir: File,\n" +
			"    private val pendingUploads: PendingScrapeUploads = PendingScrapeUploads.shared,\n" +
			") : AudioTagFileWriter {\n" +
			"\n" +
			"    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {\n" +
			"        pendingUploads.forSong(song.id)?.let {\n" +
			"            HostNotice.PendingUpload.fail()\n" +
			"        }\n" +
			"        val source = sourceRepository.getSource(song.sourceId)\n" +
			"        val plan = HostApi.Write.tagWebDav(server = source, path = song.path)\n" +
			"        plan.failure?.let { return it }\n" +
			"        val url = requireNotNull(plan.url)\n" +
			"        val remote = requireNotNull(source)\n" +
			"        val password = credentialsRepository.getPassword(remote.id)\n" +
			"            ?: return HostApi.Write.tagFailure(kind = \"password\", message = null)\n" +
			"        val client = webDavClientFactory().newSession()\n" +
			"        client.authenticate(remote.username.orEmpty(), password)\n" +
			"        val temp = try {\n" +
			"            tempDir.mkdirs()\n" +
			"            File.createTempFile(\"muses-scrape-\", requireNotNull(plan.extension), tempDir)\n" +
			"        } catch (e: Exception) { return HostApi.Write.tagFailure(kind = \"temp\", message = e.message) }\n" +
			"        try {\n" +
			"            hostAttempt({ client.get(url, temp) }) { e -> return HostApi.Write.tagFailure(kind = \"download\", message = e.message) }\n" +
			"            val original = withContext(Dispatchers.IO) { audioFileHash(temp) }\n" +
			"            val result = withContext(Dispatchers.IO) { tagPort.writeAndVerify(temp, changes, coverBytes) }\n" +
			"            if (!result.ok) return result\n" +
			"            val upload = HostApi.Write.tagUpload(title = song.title, changes = changes, format = changes.lyricsFormat?.wire)\n" +
			"            val task = pendingUploads.prepare(song.id, remote.id, requireNotNull(remote.url), url,\n" +
			"                upload.title, temp, original, upload.metadata)\n" +
			"            return if (pendingUploads.upload(task, client)) FileWriteResult(ok = true)\n" +
			"                else HostApi.Write.tagFailure(kind = \"pending\", message = null)\n" +
			"        } finally { temp.delete() }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"class SourceTagWriter(private val local: AudioTagFileWriter, private val remote: AudioTagFileWriter) :\n" +
			"    AudioTagFileWriter by local {\n" +
			"    override suspend fun captureSnapshot(song: Song) =\n" +
			"        if (song.sourceType == SourceType.LOCAL) local.captureSnapshot(song) else null\n" +
			"\n" +
			"    override suspend fun write(song: Song, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult =\n" +
			"        when (song.sourceType) {\n" +
			"            SourceType.LOCAL -> local.write(song, changes, coverBytes)\n" +
			"            SourceType.WEBDAV -> remote.write(song, changes, coverBytes)\n" +
			"            SourceType.ONLINE -> FileWriteResult(false, \"online_unsupported\", HostNotice.OnlineReadOnly.text)\n" +
			"        }\n" +
			"}\n",
	},
	"review": {
		"ScrapeViewModel": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.OnlineTextMatchFailReason\n" +
			"import com.muses.player.core.model.scrape.OnlineTextMatchResult\n" +
			"import com.muses.player.core.model.scrape.ScrapeCandidate\n" +
			"import com.muses.player.core.scrape.cover.CoverMatcher\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverMatchFailReason\n" +
			"import com.muses.player.core.scrape.cover.OnlineCoverMatchResult\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.text.TextMetaMatcher\n" +
			"import com.muses.player.core.scrape.writeback.WritebackInProgressException\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.NonCancellable\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.coroutines.Job\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.coroutineScope\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.flow.StateFlow\n" +
			"import kotlinx.coroutines.launch\n" +
			"\n" +
			"class ScrapeViewModel(\n" +
			"    private val queueStore: ScrapeQueueStore,\n" +
			"    private val textMetaMatcher: TextMetaMatcher,\n" +
			"    private val coverMatcher: CoverMatcher,\n" +
			"    private val writebackOrchestrator: WritebackOrchestrator,\n" +
			"    private val songRepository: SongRepository,\n" +
			"    internal val workflowScope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),\n" +
			") : BatchBindings() {\n" +
			"    private var matchingJob: Job? = null\n" +
			"    private var writebackJob: Job? = null\n" +
			"    private var interruptedPreview = ScrapePageState.Preview(emptyList())\n" +
			"    private var resultPreview = ScrapePageState.Preview(emptyList())\n" +
			"    private val reviewTracker = ReviewQueueTracker()\n" +
			"    val pendingReviewQueue: StateFlow<List<String>> = reviewTracker.queue\n" +
			"    var lastJournalId: String? = null\n" +
			"        private set\n" +
			"\n" +
			"    internal val initialLoad = reloadQueue()\n" +
			"\n" +
			"    init {\n" +
			"        workflowScope.launch { queueStore.updated.collect { reloadQueue() } }\n" +
			"    }\n" +
			"\n" +
			"    fun reloadQueue() = workflowScope.launch {\n" +
			"            hostAttempt({\n" +
			"                val ids = queueStore.load().map { it.songId }\n" +
			"                _queueSongIds.value = ids\n" +
			"                val songs = songRepository.getSongs(ids)\n" +
			"                _queueTitles.value = songs.mapValues { it.value.title }\n" +
			"\n" +
			"                val journal = writebackOrchestrator.getCurrentRollbackJournal()\n" +
			"            _pendingUndo.value = HostApi.Batch.batchProgressPending(\n" +
			"                journalId = journal?.journalId,\n" +
			"                saved = journal?.entries?.map { it.fileSaved },\n" +
			"            )\n" +
			"        }) { _ ->\n" +
			"                _errorMessage.value = HostApi.Review.batchIssue(operation = \"load\", busy = null)\n" +
			"            }\n" +
			"    }\n" +
			"\n" +
			"    fun removeFromQueue(songIds: List<String>) {\n" +
			"        workflowScope.launch { queueStore.remove(songIds) }\n" +
			"    }\n" +
			"\n" +
			"    fun clearQueue() {\n" +
			"        workflowScope.launch { queueStore.clear() }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun matchTextAndCover(song: Song): Pair<OnlineTextMatchResult, OnlineCoverMatchResult> =\n" +
			"        coroutineScope {\n" +
			"            val query = HostApi.Batch.matchQuery(song.copy(lyrics = null))\n" +
			"        val text = async {\n" +
			"            hostAttempt({ textMetaMatcher.match(query.text) }) { _ -> OnlineTextMatchResult.Fail(OnlineTextMatchFailReason.NETWORK) }\n" +
			"        }\n" +
			"        val cover = async {\n" +
			"            hostAttempt({ coverMatcher.match(query.cover) }) { _ -> OnlineCoverMatchResult.Fail(OnlineCoverMatchFailReason.NETWORK) }\n" +
			"        }\n" +
			"        text.await() to cover.await()\n" +
			"        }\n" +
			"\n" +
			"    override fun dispatchBatch(operation: String, id: String?): String? {\n" +
			"        val page = _pageState.value\n" +
			"        val preview = page as? ScrapePageState.Preview\n" +
			"        val mode = when (page) {\n" +
			"            ScrapePageState.Queue -> \"queue\"\n" +
			"            is ScrapePageState.Matching -> \"matching\"\n" +
			"            is ScrapePageState.Preview -> \"preview\"\n" +
			"            is ScrapePageState.Writing -> \"writing\"\n" +
			"            is ScrapePageState.Result -> \"result\"\n" +
			"        }\n" +
			"        val review = preview?.takeIf { operation == \"startReviewQueue\" }\n" +
			"        val intent = HostApi.Batch.batchIntent(\n" +
			"            operation, mode, id, _pendingUndo.value?.journalId, (page as? ScrapePageState.Result)?.journalId,\n" +
			"            matchingJob?.isActive == true, _undoing.value,\n" +
			"            if (operation == \"start\") _queueSongIds.value else emptyList(), _throttledIds.value,\n" +
			"            review?.items.orEmpty().map { it.songId }, review?.noMatchIds.orEmpty(),\n" +
			"        ) ?: return null\n" +
			"        when (intent.effect) {\n" +
			"            \"match\" -> matchSongs(intent.ids, preview ?: ScrapePageState.Preview(emptyList()), requireNotNull(intent.start))\n" +
			"            \"stop\" -> { matchingJob?.cancel(); _pageState.value = interruptedPreview }\n" +
			"            \"stopWriteback\" -> writebackJob?.cancel()\n" +
			"            \"undo\" -> undo(requireNotNull(intent.id), intent.pending)\n" +
			"            \"reviewWritebackFailure\" -> _pageState.value = resultPreview.copy(\n" +
			"                items = resultPreview.items.batch(\"focus\") { put(\"id\", intent.id) })\n" +
			"            \"startReviewQueue\" -> return reviewTracker.start(intent.ids)\n" +
			"            \"queue\" -> {\n" +
			"                matchingJob?.cancel()\n" +
			"                _pageState.value = ScrapePageState.Queue\n" +
			"                _errorMessage.value = null\n" +
			"                reloadQueue()\n" +
			"            }\n" +
			"        }\n" +
			"        return null\n" +
			"    }\n" +
			"\n" +
			"    private fun progress(cmd: String, missing: List<String>, input: JsonObjectBuilder.() -> Unit): MatchProgress =\n" +
			"        HostApi.Batch.batchProgress(cmd = cmd, missing = missing, failed = _throttledIds.value, fields = input).also {\n" +
			"            _throttledIds.value = it.failed\n" +
			"            _throttleMessage.value = it.message\n" +
			"        }\n" +
			"\n" +
			"    private fun matchSongs(ids: List<String>, base: ScrapePageState.Preview, start: BatchStatus) {\n" +
			"        val retry = _pageState.value is ScrapePageState.Preview\n" +
			"        _errorMessage.value = null\n" +
			"        _throttledIds.value = start.failed\n" +
			"        _throttleMessage.value = start.message\n" +
			"        interruptedPreview = base\n" +
			"        _pageState.value = ScrapePageState.Matching(start.current, start.count, start.label)\n" +
			"        matchingJob = workflowScope.launch {\n" +
			"            val items = base.items.toMutableList()\n" +
			"            hostAttempt({\n" +
			"                ids.forEachIndexed { index, songId ->\n" +
			"                    _pageState.value = HostApi.Review.matchingRow(index = index, total = ids.size, title = _queueTitles.value[songId], active = false)\n" +
			"                    val song = songRepository.getSong(songId)\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    val match = if (song == null) {\n" +
			"                        queueStore.remove(listOf(songId))\n" +
			"                        null\n" +
			"                    } else {\n" +
			"                        _pageState.value = HostApi.Review.matchingRow(index = index, total = ids.size, title = song.title, active = true)\n" +
			"                        if (retry) {\n" +
			"                            textMetaMatcher.invalidateNegativeCache(songId)\n" +
			"                            coverMatcher.invalidateNegativeCache(songId)\n" +
			"                        }\n" +
			"                        matchTextAndCover(song)\n" +
			"                    }\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    val i = items.indexOfFirst { it.songId == songId }\n" +
			"                    val next = progress(\"match\", interruptedPreview.noMatchIds) {\n" +
			"                        put(\"id\", songId)\n" +
			"                        put(\"song\", payload(song))\n" +
			"                        put(\"match\", payload(match))\n" +
			"                        put(\"previous\", payload(items.getOrNull(i)))\n" +
			"                    }\n" +
			"                    if (next.remove) items.removeAll { it.songId == songId }\n" +
			"                    next.item?.let { if (i < 0) items.add(it) else items[i] = it }\n" +
			"                    interruptedPreview = ScrapePageState.Preview(items.toList(), next.missing)\n" +
			"                }\n" +
			"            }) { _ ->\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                _errorMessage.value = HostApi.Review.batchIssue(operation = \"match\", busy = null)\n" +
			"            }\n" +
			"            _pageState.value = interruptedPreview\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    /** 停止网络匹配，保留已完成的候选；未处理歌曲仍在队列中。 */\n" +
			"    internal fun editPreview(body: JsonObject) = updatePreview { it.copy(items = it.items.applyPreview(body)) }\n" +
			"\n" +
			"    override fun applyPreviewCommand(body: JsonObject) = editPreview(body)\n" +
			"    fun setWritebackSelection(fieldsBySong: Map<String, Set<String>>) = updatePreview { state ->\n" +
			"        state.copy(items = state.items.batch(\"byId\") { put(\"selection\", payload(fieldsBySong)) })\n" +
			"    }\n" +
			"\n" +
			"    private inline fun updatePreview(transform: (ScrapePageState.Preview) -> ScrapePageState.Preview) {\n" +
			"        val state = _pageState.value as? ScrapePageState.Preview ?: return\n" +
			"        _pageState.value = transform(state)\n" +
			"    }\n" +
			"\n" +
			"    fun dismissError() { _errorMessage.value = null }\n" +
			"\n" +
			"    /** 写回中停止：已确认保存的歌曲保留在撤销记录中，未开始的歌曲不再写入。 */\n" +
			"    fun confirmWriteback() = confirmWriteback(emptyMap())\n" +
			"\n" +
			"    fun confirmWriteback(reviewedCovers: Map<String, ByteArray>) {\n" +
			"        val state = _pageState.value as? ScrapePageState.Preview ?: return\n" +
			"        val selected = buildMap {\n" +
			"            for (part in state.items.chunked(64)) putAll(HostApi.Batch.previewChanges(part))\n" +
			"        }\n" +
			"        if (selected.isEmpty()) return\n" +
			"        _errorMessage.value = null\n" +
			"        _pageState.value = ScrapePageState.Writing(selected.size)\n" +
			"        writebackJob = workflowScope.launch {\n" +
			"            try {\n" +
			"                val songs = songRepository.getSongs(selected.keys.toList())\n" +
			"                val changes = selected.filterKeys { it in songs }\n" +
			"                if (changes.isEmpty()) {\n" +
			"                    _errorMessage.value = HostApi.Review.batchIssue(operation = \"missing\", busy = null)\n" +
			"                    _pageState.value = state\n" +
			"                    return@launch\n" +
			"                }\n" +
			"                val applied = writebackOrchestrator.applyScrapeChanges(\n" +
			"                    candidates = songs.values.map { ScrapeCandidate(it.id, it) },\n" +
			"                    checkedIds = changes.keys, changesMap = changes,\n" +
			"                    reviewedCovers = reviewedCovers,\n" +
			"                )\n" +
			"                lastJournalId = applied.journalId\n" +
			"                val next = progress(\"complete\", state.noMatchIds) { put(\"results\", payload(applied.results)) }\n" +
			"                resultPreview = state.copy(items = state.items.filterNot { it.songId in next.saved }, noMatchIds = next.missing)\n" +
			"                _pageState.value = ScrapePageState.Result(\n" +
			"                    applied.results, applied.journalId, state.items.associate { it.songId to it.songTitle },\n" +
			"                )\n" +
			"                hostAttempt({\n" +
			"                    queueStore.remove(next.saved.toList())\n" +
			"                    reloadQueue()\n" +
			"                }) { _ -> _errorMessage.value = HostApi.Review.batchIssue(operation = \"refresh\", busy = null) }\n" +
			"            } catch (e: CancellationException) {\n" +
			"                // 停止后回到候选页：已确认保存的歌曲保留在撤销记录中，未写入的仍在队列。\n" +
			"                val confirmed = withContext(NonCancellable) {\n" +
			"                    writebackOrchestrator.getCurrentRollbackJournal()?.entries?.count { it.fileSaved } ?: 0\n" +
			"                }\n" +
			"                _pageState.value = state\n" +
			"                _errorMessage.value = HostApi.Batch.batchProgressCancel(confirmed = confirmed)\n" +
			"                reloadQueue()\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                _errorMessage.value = HostApi.Review.batchIssue(operation = \"save\", busy = (e as? WritebackInProgressException)?.message)\n" +
			"                _pageState.value = state\n" +
			"            } finally {\n" +
			"                writebackJob = null\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun undo(id: String, pending: Boolean) {\n" +
			"        _undoing.value = true\n" +
			"        workflowScope.launch {\n" +
			"            try {\n" +
			"                val result = writebackOrchestrator.revertScrapeJournal(id)\n" +
			"                val plan = HostApi.Batch.batchProgressUndo(\n" +
			"                    pending = pending,\n" +
			"                    reverted = result.reverted,\n" +
			"                    failed = result.failed,\n" +
			"                    unconfirmed = result.unconfirmed,\n" +
			"                )\n" +
			"                if (plan.error != null) _errorMessage.value = plan.error else lastJournalId = null\n" +
			"                if (plan.queue) _pageState.value = ScrapePageState.Queue\n" +
			"                if (plan.refresh) reloadQueue().join()\n" +
			"            } catch (e: CancellationException) { throw e }\n" +
			"            catch (e: Exception) { _errorMessage.value = HostApi.Review.batchIssue(operation = \"undo\", busy = (e as? WritebackInProgressException)?.message) }\n" +
			"            finally { _undoing.value = false }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun discardPendingUndo() { discardPendingUndoJob() }\n" +
			"\n" +
			"    internal fun discardPendingUndoJob(): Job? {\n" +
			"        val info = _pendingUndo.value ?: return null\n" +
			"        return workflowScope.launch {\n" +
			"            hostAttempt({\n" +
			"                writebackOrchestrator.discardRollbackJournal(info.journalId)\n" +
			"                reloadQueue().join()\n" +
			"            }) { e ->\n" +
			"                _errorMessage.value = HostApi.Review.batchIssue(operation = \"discard\", busy = (e as? WritebackInProgressException)?.message)\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"    fun advanceReview(songId: String): String? = reviewTracker.advance(songId)\n" +
			"    fun cancelReviewQueue() { reviewTracker.cancel() }\n" +
			"\n" +
			"    fun refreshAfterExternalWriteback(songId: String) {\n" +
			"        val state = _pageState.value as? ScrapePageState.Preview\n" +
			"        val next = HostApi.Review.afterSave(id = songId, items = state?.items.orEmpty().map { it.songId },\n" +
			"            missing = state?.noMatchIds.orEmpty(), failed = _throttledIds.value)\n" +
			"        if (state != null) _pageState.value = state.copy(\n" +
			"            items = next.retained.map(state.items::get), noMatchIds = next.missing)\n" +
			"        _throttledIds.value = next.failed\n" +
			"        if (next.clear) _throttleMessage.value = null\n" +
			"        workflowScope.launch {\n" +
			"            hostAttempt({ queueStore.remove(listOf(songId)) }) { _ -> _errorMessage.value = HostApi.Review.batchIssue(operation = \"queue\", busy = null) }\n" +
			"            reloadQueue()\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
		"ScrapeReviewViewModel": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.scrape.ScrapeCandidate\n" +
			"import com.muses.player.core.scrape.editmeta.AbortSignal\n" +
			"import com.muses.player.core.scrape.editmeta.EditCloudMetaResult\n" +
			"import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import com.muses.player.core.scrape.writeback.readLocalAudioRevision\n" +
			"import java.util.concurrent.atomic.AtomicBoolean\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.Job\n" +
			"import kotlinx.coroutines.launch\n" +
			"\n" +
			"/** 搜索词（title/artist/album 三输入，默认预填本地值） */\n" +
			"val ReviewKeyword.titleBlank: Boolean get() = title.isBlank()\n" +
			"\n" +
			"/**\n" +
			" * 单曲刮削审核编排：EditCloudMetaSearch 三维多候选查询 → 审核切换/勾选 → WritebackOrchestrator 写回。\n" +
			" *\n" +
			" * 协程红线：所有 catch 前置 rethrow CancellationException。引擎内部已把 AbortSignal 折算为\n" +
			" * ABORTED 状态正常返回（EditSearchAbortedException 被引擎消化），VM 层只需保证\n" +
			" * 重搜取消前次 job 时不吞其它 CancellationException。\n" +
			" */\n" +
			"class ScrapeReviewViewModel constructor(\n" +
			"    songId: String?,\n" +
			"    queueCsv: String?,\n" +
			"    private val editCloudMetaSearch: EditCloudMetaSearch,\n" +
			"    private val songRepository: SongRepository,\n" +
			"    private val writebackOrchestrator: WritebackOrchestrator,\n" +
			"    private val queueStore: com.muses.player.core.scrape.queue.ScrapeQueueStore,\n" +
			"    private val draftStore: ScrapeReviewDraftStore? = null,\n" +
			"    private val readDraftFileRevision: suspend (Song) -> String? = ::readLocalAudioRevision,\n" +
			"    private val lrcApiSettings: com.muses.player.core.scrape.international.LrcApiSettingsStore? = null,\n" +
			"    internal val workflowScope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),\n" +
			") : ReviewController() {\n" +
			"    private var draftFileRevision: String? = null\n" +
			"    private var draftSongBaseline: String? = null\n" +
			"    private var lastReview: ScrapeReviewState.Review? = null\n" +
			"    private var reviewState: ScrapeReviewState\n" +
			"        get() = _state.value\n" +
			"        set(value) {\n" +
			"            _state.value = value\n" +
			"            if (value is ScrapeReviewState.Review) {\n" +
			"                lastReview = value\n" +
			"                saveDraft()\n" +
			"            } else if (value is ScrapeReviewState.Success) {\n" +
			"                lastReview = null\n" +
			"                currentSong?.id?.let { draftStore?.clear(it) }\n" +
			"            }\n" +
			"        }\n" +
			"\n" +
			"    private fun saveDraft() {\n" +
			"        lastReview?.let { draftStore?.save(reviewDraft(it, _keyword.value, _searchSources.value, draftFileRevision, draftSongBaseline ?: draftBaseline(it.song))) }\n" +
			"    }\n" +
			"\n" +
			"    private var diagnosticJob: Job? = null\n" +
			"    private var diagnosticSeq = 0\n" +
			"\n" +
			"    fun startSourceDiagnostics() {\n" +
			"        val song = currentSong ?: return\n" +
			"        val query = diagnosticQuery(song) ?: return\n" +
			"        stopSourceDiagnostics()\n" +
			"        val seq = ++diagnosticSeq\n" +
			"        val sources = _searchSources.value\n" +
			"        _diagnostics.value = SourceDiagnosticsState(query = query, sources = sources, running = true,\n" +
			"            targets = editCloudMetaSearch.diagnosticTargets(sources.searchOptions()))\n" +
			"        fun receive(event: String, row: com.muses.player.core.scrape.editmeta.SourceDiagnosticResult? = null) {\n" +
			"            HostApi.Review.diagnosisEvent(event = event, expected = seq, actual = diagnosticSeq, state = _diagnostics.value, row = row)?.let { _diagnostics.value = it }\n" +
			"        }\n" +
			"        diagnosticJob = workflowScope.launch {\n" +
			"            try {\n" +
			"                editCloudMetaSearch.diagnose(query, sources.searchOptions()) { row ->\n" +
			"                    receive(\"row\", row)\n" +
			"                }\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (_: Exception) {\n" +
			"                receive(\"fail\")\n" +
			"            } finally {\n" +
			"                receive(\"stop\")\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun stopSourceDiagnostics() {\n" +
			"        ++diagnosticSeq\n" +
			"        diagnosticJob?.cancel()\n" +
			"        diagnosticJob = null\n" +
			"        _diagnostics.value = _diagnostics.value.copy(running = false)\n" +
			"    }\n" +
			"\n" +
			"    /** 审核目标歌曲（写回时组装 ScrapeCandidate 快照） */\n" +
			"    var currentSong: Song? = null\n" +
			"        private set\n" +
			"\n" +
			"    /** 最近一次写回的 songId（S3「应用并下一首」宿主推进待审队列用） */\n" +
			"    var lastWrittenSongId: String? = null\n" +
			"        private set\n" +
			"\n" +
			"    /** 批量模式队列上下文（design §2.1：逗号分隔 songId；S3「应用并下一首」接线备用） */\n" +
			"    val reviewQueue: List<String>\n" +
			"\n" +
			"    /** 队列中当前 songId 的下一首（无则 null） */\n" +
			"    private val nextSongId: String?\n" +
			"\n" +
			"    /** 搜索代数：旧结果不得覆盖新结果 */\n" +
			"    private var searchSeq: Int = 0\n" +
			"\n" +
			"    /** 当前搜索 job（重搜时取消前次） */\n" +
			"    private var searchJob: Job? = null\n" +
			"\n" +
			"    /** 当前搜索的 abort 标志（重搜时置 true 中止前次查询的 provider 检查点） */\n" +
			"    private var searchAbortFlag: AtomicBoolean = AtomicBoolean(false)\n" +
			"\n" +
			"    init {\n" +
			"        val nav = HostApi.Review.reviewLifecycleNavigation(queue = queueCsv, id = songId)\n" +
			"        reviewQueue = nav.queue\n" +
			"        nextSongId = nav.next\n" +
			"        workflowScope.launch {\n" +
			"            if (songId.isNullOrBlank()) {\n" +
			"                reviewState = ScrapeReviewState.Empty(HostNotice.MissingSong.text)\n" +
			"                return@launch\n" +
			"            }\n" +
			"            val song = songRepository.getSong(songId)\n" +
			"            if (song == null) {\n" +
			"                reviewState = ScrapeReviewState.Empty(HostNotice.SongDeleted.text)\n" +
			"                return@launch\n" +
			"            }\n" +
			"            currentSong = song\n" +
			"            val draft = hostAttempt({\n" +
			"                draftStore?.load(songId)\n" +
			"            }) { _ ->\n" +
			"                reportApplyError(HostNotice.DraftRead.text)\n" +
			"                null\n" +
			"            }\n" +
			"            if (draft != null) {\n" +
			"                hostAttempt({\n" +
			"                    draftFileRevision = readDraftFileRevision(song)\n" +
			"                    val restored = draft.restore(song, nextSongId, draftFileRevision)\n" +
			"                    draftFileRevision = draft.fileRevision\n" +
			"                    draftSongBaseline = draft.baseline\n" +
			"                    _keyword.value = draft.keyword\n" +
			"                    _searchSources.value = draft.sources\n" +
			"                    reviewState = restored\n" +
			"                    return@launch\n" +
			"                }) { _ ->\n" +
			"                    draftStore?.clear(songId)\n" +
			"                    reportApplyError(HostNotice.DraftIncompatible.text)\n" +
			"                }\n" +
			"            }\n" +
			"            _keyword.value = HostApi.Review.reviewSeed(title = song.title, artist = song.artist, album = song.album)\n" +
			"            search()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    val lrcApiBaseUrl = lrcApiSettings?.baseUrl ?: kotlinx.coroutines.flow.flowOf(com.muses.player.core.scrape.international.DEFAULT_LRC_API_URL)\n" +
			"    fun saveLrcApiBaseUrl(value: String) {\n" +
			"        workflowScope.launch {\n" +
			"            hostAttempt({\n" +
			"                lrcApiSettings?.setBaseUrl(value)\n" +
			"                _applyError.value = null\n" +
			"            }) { e -> reportApplyError(HostNotice.LrcSettings.detail(e)) }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    // ── 搜索词编辑 ─────────────────────────────────────────\n" +
			"\n" +
			"    override fun changedInput() = saveDraft()\n" +
			"\n" +
			"    override fun publish(review: ScrapeReviewState.Review) {\n" +
			"        reviewState = review\n" +
			"    }\n" +
			"\n" +
			"    fun search() = startSearch(false)\n" +
			"    fun retryFailedSources() = startSearch(true)\n" +
			"\n" +
			"    private fun startSearch(retry: Boolean) {\n" +
			"        stopSourceDiagnostics()\n" +
			"        if (!maySearch(retry)) return\n" +
			"        val previous = if (retry) _state.value as? ScrapeReviewState.Review else null\n" +
			"        launchSearch(previous?.song ?: currentSong ?: return, previous)\n" +
			"    }\n" +
			"\n" +
			"    private fun launchSearch(song: Song, previous: ScrapeReviewState.Review?) {\n" +
			"        val kw = previous?.keyword ?: _keyword.value\n" +
			"        val sources = previous?.sources ?: _searchSources.value\n" +
			"        _applyError.value = null\n" +
			"        cancelAiMatching()\n" +
			"        searchAbortFlag.set(true)\n" +
			"        searchJob?.cancel()\n" +
			"        val seq = ++searchSeq\n" +
			"        val flag = AtomicBoolean(false)\n" +
			"        searchAbortFlag = flag\n" +
			"        val signal = AbortSignal { flag.get() }\n" +
			"        reviewState = previous?.copy(retryingFailures = true) ?: ScrapeReviewState.Searching\n" +
			"        searchJob = workflowScope.launch {\n" +
			"            try {\n" +
			"                val fresh = previous?.song ?: songRepository.getSong(song.id) ?: HostNotice.SongRemoved.fail()\n" +
			"                val revision = if (previous == null) readDraftFileRevision(fresh) else draftFileRevision\n" +
			"                if (seq != searchSeq) return@launch\n" +
			"                val query = HostApi.Review.reviewQuery(id = fresh.id, keyword = kw, ms = fresh.durationMs, seconds = fresh.durationSec)\n" +
			"                val result = if (previous == null) editCloudMetaSearch.search(query, sources.searchOptions(), signal)\n" +
			"                    else editCloudMetaSearch.retryFailed(query, EditCloudMetaResult(previous.text, previous.cover, previous.lyrics), signal)\n" +
			"                if (seq != searchSeq) return@launch\n" +
			"                val latest = if (previous == null) null else (_state.value as? ScrapeReviewState.Review ?: return@launch)\n" +
			"                val plan = HostApi.Review.reviewResults(result = result,\n" +
			"                    current = latest?.let { JsonObject(payload(it).jsonObject - setOf(\"text\", \"cover\", \"lyrics\")) } ?: JsonNull,\n" +
			"                    song = if (latest == null) payload(fresh) else JsonNull, sources = sources, next = nextSongId, keyword = kw)\n" +
			"                if (previous == null) {\n" +
			"                    currentSong = fresh\n" +
			"                    draftFileRevision = revision\n" +
			"                    draftSongBaseline = draftBaseline(fresh)\n" +
			"                }\n" +
			"                reviewState = plan.review ?: ScrapeReviewState.Empty(\n" +
			"                    requireNotNull(plan.error), result.takeIf { plan.failures })\n" +
			"            } catch (e: CancellationException) { throw e }\n" +
			"            catch (_: Exception) {\n" +
			"                if (seq != searchSeq) return@launch\n" +
			"                if (previous == null) reviewState = ScrapeReviewState.Empty(HostNotice.SearchRetry.text)\n" +
			"                else reportApplyError(HostNotice.RetryFailed.text)\n" +
			"            } finally {\n" +
			"                if (seq == searchSeq && previous != null) {\n" +
			"                    val latest = _state.value as? ScrapeReviewState.Review\n" +
			"                    if (latest?.retryingFailures == true) reviewState = latest.copy(retryingFailures = false)\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun apply() = apply(null)\n" +
			"\n" +
			"    fun apply(reviewedCover: ByteArray?) {\n" +
			"        stopSourceDiagnostics()\n" +
			"        val s = _state.value as? ScrapeReviewState.Review ?: return\n" +
			"        fun failed(plan: ReviewOutcome): Boolean {\n" +
			"            val error = plan.error ?: return false\n" +
			"            reviewState = if (plan.expired)\n" +
			"                s.copy(checkedFields = emptySet(), draftBaselineChanged = true) else s\n" +
			"            reportApplyError(error)\n" +
			"            return true\n" +
			"        }\n" +
			"        val decision = HostApi.Review.reviewLifecycleApply(\n" +
			"            state = s,\n" +
			"            matching = _aiState.value == ScrapeAiState.Matching,\n" +
			"            revision = draftFileRevision,\n" +
			"        ) ?: return\n" +
			"        _applyError.value = null\n" +
			"        if (failed(decision)) return\n" +
			"        cancelAiMatching()\n" +
			"        val song = s.song\n" +
			"        val changes = requireNotNull(decision.changes)\n" +
			"        reviewState = ScrapeReviewState.Writing\n" +
			"        workflowScope.launch {\n" +
			"            hostAttempt({\n" +
			"                val result = writebackOrchestrator.applyScrapeChanges(\n" +
			"                    candidates = listOf(ScrapeCandidate(songId = song.id, song = song, expectedFileRevision = draftFileRevision)),\n" +
			"                    checkedIds = setOf(song.id),\n" +
			"                    changesMap = mapOf(song.id to changes),\n" +
			"                    reviewedCovers = if (reviewedCover != null) mapOf(song.id to reviewedCover) else emptyMap(),\n" +
			"                )\n" +
			"                val outcome = HostApi.Review.reviewLifecycleFinish(row = result.results.singleOrNull())\n" +
			"                if (failed(outcome)) return@launch\n" +
			"                lastWrittenSongId = song.id\n" +
			"                // 写回成功即出队（与批量 confirmWriteback 语义一致，避免队列残留已处理歌曲）\n" +
			"                hostAttempt({\n" +
			"                    queueStore.remove(listOf(song.id))\n" +
			"                }) { _ ->\n" +
			"                    // 出队失败不阻断成功态（队列页 reloadQueue 有懒清理）\n" +
			"                }\n" +
			"                reviewState = ScrapeReviewState.Success(nextSongId, outcome.coverSkipped)\n" +
			"            }) { e ->\n" +
			"                reviewState = s\n" +
			"                reportApplyError(HostNotice.WriteRetry.detail(e))\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun reportApplyError(message: String) {\n" +
			"        _applyError.value = message\n" +
			"    }\n" +
			"}\n",
		"MyGoScrape": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.data.repository.GoLibrary\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.scrape.cover.CoverMatcher\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.text.TextMetaMatcher\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlin.io.encoding.Base64\n" +
			"import kotlin.random.Random\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.flow.first\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.launch\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"/** 通过 MyGo 使用原刮削队列和匹配流程。 */\n" +
			"class MyGoScrape(\n" +
			"    private val store: ScrapeQueueStore,\n" +
			"    textMatcher: TextMetaMatcher,\n" +
			"    coverMatcher: CoverMatcher,\n" +
			"    private val orchestrator: WritebackOrchestrator,\n" +
			"    private val songs: SongRepository,\n" +
			") {\n" +
			"    private val dispatcher = Dispatchers.Default.limitedParallelism(1)\n" +
			"    private val scope = CoroutineScope(SupervisorJob() + dispatcher)\n" +
			"    private val viewModel = ScrapeViewModel(store, textMatcher, coverMatcher, orchestrator, songs, scope)\n" +
			"    private val actions = Mutex()\n" +
			"    private var previewRevision = Random.nextLong(1L shl 51)\n" +
			"    private var lastPreview: ScrapePageState.Preview? = null\n" +
			"    private data class HistoryReview(val token: Long, val preview: com.muses.player.core.scrape.writeback.HistoryPreview)\n" +
			"    private var historyReview: HistoryReview? = null\n" +
			"    private var historyRestoring = false\n" +
			"    private var historyVersion = 0\n" +
			"    private var historyMessage: String? = null\n" +
			"\n" +
			"    suspend fun enqueueUntaggedAfterScan(settings: SettingsRepository) {\n" +
			"        if (!settings.autoScrapeEnabled.first()) return\n" +
			"        val ids = GoLibrary.untaggedIds()\n" +
			"        if (ids.isNotEmpty()) store.enqueue(ids)\n" +
			"    }\n" +
			"\n" +
			"    private fun plan(body: JsonObject, refreshed: Boolean = false): ScrapeAction {\n" +
			"        val page = viewModel.pageState.value\n" +
			"        val preview = page as? ScrapePageState.Preview\n" +
			"        return HostApi.Batch.scrapeAction(\n" +
			"            body = body, queue = page == ScrapePageState.Queue,\n" +
			"            running = page is ScrapePageState.Writing || page is ScrapePageState.Matching,\n" +
			"            busy = viewModel.undoing.value, pending = viewModel.pendingUndo.value?.journalId,\n" +
			"            result = (page as? ScrapePageState.Result)?.journalId, restoring = historyRestoring,\n" +
			"            token = historyReview?.token, refreshed = refreshed, revision = preview?.let(::revisionOf),\n" +
			"            items = preview?.items?.map { it.songId }\n" +
			"        ).also { it.error?.let { reason -> error(reason) } }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun request(body: JsonObject): JsonObject = withContext(dispatcher) {\n" +
			"        viewModel.initialLoad.join()\n" +
			"        actions.withLock {\n" +
			"            var reviewFirstId: String? = null\n" +
			"            val command = plan(body)\n" +
			"            val id = command.id\n" +
			"            val steps = ArrayDeque(command.steps)\n" +
			"            while (steps.isNotEmpty()) when (val step = steps.removeFirst()) {\n" +
			"                \"history\" -> return@withLock historyRequest(command)\n" +
			"                \"enqueue\" -> {\n" +
			"                    val songId = requireNotNull(id) { HostNotice.MissingId.text }\n" +
			"                    HostApi.Review.reviewCheckSong(source = songs.getSong(songId)?.sourceType?.name, batch = true)?.let { error(it) }\n" +
			"                    store.enqueue(listOf(songId))\n" +
			"                }\n" +
			"                \"review\" -> {\n" +
			"                    val preview = viewModel.pageState.value as ScrapePageState.Preview\n" +
			"                    val item = preview.items[command.index]\n" +
			"                    return@withLock buildJsonObject { put(\"lyrics\", HostApi.Batch.previewLyrics(item)) }\n" +
			"                }\n" +
			"                \"apply\" -> {\n" +
			"                    val preview = viewModel.pageState.value as ScrapePageState.Preview\n" +
			"                    val fields = workflowJson.decodeFromJsonElement<Map<String, Set<String>>>(body.getValue(\"fields\"))\n" +
			"                    val selected = command.selected.map(preview.items::get)\n" +
			"                    val current = songs.getSongs(fields.keys.toList())\n" +
			"                    for (part in selected.chunked(32)) {\n" +
			"                        val ids = part.map { it.songId }.toSet()\n" +
			"                        check(HostApi.Batch.checkSelection(\n" +
			"                            items = part,\n" +
			"                            fields = payload(fields.filterKeys { it in ids }),\n" +
			"                            current = payload(current.filterKeys { it in ids }),\n" +
			"                        )) { HostNotice.SelectionChanged.text }\n" +
			"                    }\n" +
			"                    check(viewModel.pageState.value === preview) { HostNotice.PreviewChanged.text }\n" +
			"                    viewModel.setWritebackSelection(fields)\n" +
			"                    viewModel.confirmWriteback()\n" +
			"                }\n" +
			"                \"verifyUndo\" -> steps.addAll(plan(body, refreshed = true).steps)\n" +
			"                else -> reviewFirstId = command.executeStep(step, viewModel, store, body, reviewFirstId)\n" +
			"            }\n" +
			"            snapshot(reviewFirstId)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun request(): JsonObject = request(buildJsonObject {})\n" +
			"\n" +
			"    private suspend fun historyRequest(command: ScrapeAction): JsonObject {\n" +
			"        val action = command.cmd\n" +
			"        if (action == \"history\") return historySnapshot()\n" +
			"        if (action == \"historyPreview\") {\n" +
			"            historyReview = null\n" +
			"            val journal = requireNotNull(command.journal)\n" +
			"            val song = requireNotNull(command.id)\n" +
			"            val review = HistoryReview(Random.nextLong(1, 1L shl 51), orchestrator.previewHistoricalEntry(journal, song))\n" +
			"            historyReview = review\n" +
			"            return historyPreviewSnapshot(review)\n" +
			"        }\n" +
			"        val review = requireNotNull(historyReview)\n" +
			"        if (action == \"historyCover\") {\n" +
			"            val bytes = requireNotNull(orchestrator.readHistoricalCover(review.preview)) { HostNotice.NoCoverSnapshot.text }\n" +
			"            return buildJsonObject { put(\"image\", Base64.Default.encode(bytes)) }\n" +
			"        }\n" +
			"        check(historyPreviewSnapshot(review)[\"blocker\"] == JsonNull) { HostNotice.RestoreBlocked.text }\n" +
			"        historyReview = null\n" +
			"        historyMessage = null\n" +
			"        historyRestoring = true\n" +
			"        scope.launch {\n" +
			"            try {\n" +
			"                val result = orchestrator.restoreHistoricalEntry(review.preview)\n" +
			"                historyMessage = HostApi.Batch.scrapePageHistory(reverted = result.reverted, failed = result.failed)\n" +
			"                viewModel.reloadQueue().join()\n" +
			"            } catch (e: CancellationException) {\n" +
			"                throw e\n" +
			"            } catch (e: Exception) {\n" +
			"                historyMessage = HostNotice.RestoreFailed.detail(e)\n" +
			"            } finally {\n" +
			"                historyRestoring = false\n" +
			"                historyVersion++\n" +
			"            }\n" +
			"        }\n" +
			"        return historySnapshot()\n" +
			"    }\n" +
			"\n" +
			"    private fun historySnapshot() = buildJsonObject {\n" +
			"        put(\"restoring\", historyRestoring)\n" +
			"        put(\"version\", historyVersion)\n" +
			"        put(\"message\", historyMessage)\n" +
			"    }\n" +
			"\n" +
			"    private fun historyPreviewSnapshot(review: HistoryReview): JsonObject = HostApi.Batch.historyPreview(\n" +
			"        token = review.token, entry = review.preview.entry.copy(coverSnapshot = null),\n" +
			"        coverSize = review.preview.entry.coverSnapshot?.length,\n" +
			"        hasRevision = review.preview.revision != null, current = review.preview.currentValues\n" +
			"    )\n" +
			"\n" +
			"    suspend fun refreshAfterSingleWriteback(songId: String) = withContext(dispatcher) {\n" +
			"        actions.withLock { viewModel.refreshAfterExternalWriteback(songId) }\n" +
			"    }\n" +
			"\n" +
			"    private fun revisionOf(preview: ScrapePageState.Preview): Long {\n" +
			"        if (lastPreview !== preview) {\n" +
			"            lastPreview = preview\n" +
			"            previewRevision++\n" +
			"        }\n" +
			"        return previewRevision\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun snapshot(reviewFirstId: String?): JsonObject {\n" +
			"        val state = viewModel.pageState.value\n" +
			"        if (state !is ScrapePageState.Preview) {\n" +
			"            lastPreview = null\n" +
			"        }\n" +
			"        val ids = when (state) {\n" +
			"            ScrapePageState.Queue, is ScrapePageState.Result -> store.load().map { it.songId }\n" +
			"            else -> emptyList()\n" +
			"        }\n" +
			"        val preview = state as? ScrapePageState.Preview\n" +
			"        val page = HostApi.Batch.scrapePage(\n" +
			"            error = viewModel.errorMessage.value, undo = viewModel.undoing.value,\n" +
			"            restoring = historyRestoring, throttle = viewModel.throttleMessage.value,\n" +
			"            remaining = viewModel.queueSongIds.value.size, first = reviewFirstId,\n" +
			"            reviewQueue = viewModel.pendingReviewQueue.value, pending = viewModel.pendingUndo.value,\n" +
			"            queued = payload(ids), matching = state as? ScrapePageState.Matching,\n" +
			"            writing = state as? ScrapePageState.Writing, result = state as? ScrapePageState.Result,\n" +
			"            revision = preview?.let(::revisionOf), unmatched = preview?.noMatchIds,\n" +
			"            networkFailed = preview?.let { viewModel.throttledIds.value },\n" +
			"            titles = preview?.let { viewModel.queueTitles.value }\n" +
			"        )\n" +
			"        if (state !is ScrapePageState.Preview) return page\n" +
			"        val rows = state.items.chunked(64).flatMap { HostApi.Batch.previewSummary(it) }\n" +
			"        return JsonObject(page + (\"candidates\" to JsonArray(rows)))\n" +
			"    }\n" +
			"}\n",
		"MyGoSingleReview": "package com.muses.player.feature.scrape\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.scrape.editmeta.EditCloudMetaSearch\n" +
			"import com.muses.player.core.scrape.editmeta.EditLyricsCandidate\n" +
			"import com.muses.player.core.scrape.international.LrcApiSettingsStore\n" +
			"import com.muses.player.core.scrape.queue.ScrapeQueueStore\n" +
			"import com.muses.player.core.scrape.writeback.WritebackOrchestrator\n" +
			"import kotlin.random.Random\n" +
			"import kotlinx.coroutines.CompletableDeferred\n" +
			"import kotlinx.coroutines.CoroutineScope\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.SupervisorJob\n" +
			"import kotlinx.coroutines.cancel\n" +
			"import kotlinx.coroutines.launch\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withContext\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"class MyGoSingleReview(\n" +
			"    private val queue: ScrapeQueueStore,\n" +
			"    private val search: EditCloudMetaSearch,\n" +
			"    private val orchestrator: WritebackOrchestrator,\n" +
			"    private val songs: SongRepository,\n" +
			"    private val drafts: ScrapeReviewDraftStore,\n" +
			"    private val lrcApiSettings: LrcApiSettingsStore,\n" +
			"    private val onSaved: suspend (String) -> Unit,\n" +
			") {\n" +
			"    private val dispatcher = Dispatchers.Default.limitedParallelism(1)\n" +
			"    private val actions = Mutex()\n" +
			"    private var active: Session? = null\n" +
			"    private var revision = Random.nextLong(1L shl 51)\n" +
			"\n" +
			"    private class Session(val id: String, val scope: CoroutineScope, val vm: ScrapeReviewViewModel) {\n" +
			"        var state: ScrapeReviewState? = null\n" +
			"        var revision = 0L\n" +
			"        val saved = CompletableDeferred<Unit>()\n" +
			"        var lyrics = emptyList<EditLyricsCandidate>()\n" +
			"        var lyricPreviews = emptyList<LyricsCandidatePreview>()\n" +
			"    }\n" +
			"\n" +
			"    suspend fun request(body: JsonObject): JsonObject = withContext(dispatcher) {\n" +
			"        actions.withLock {\n" +
			"            val gate = HostApi.Review.reviewGate(body = body, current = active?.id, writing = active?.vm?.state?.value == ScrapeReviewState.Writing)\n" +
			"            gate.error?.let { error(it) }\n" +
			"            val id = gate.id ?: return@withLock buildJsonObject {}\n" +
			"            val action = gate.action\n" +
			"            if (action == \"open\") {\n" +
			"                HostApi.Review.reviewCheckSong(source = songs.getSong(id)?.sourceType?.name, batch = false)?.let { error(it) }\n" +
			"                val ids = gate.queue ?: queue.load().map { it.songId }\n" +
			"                active?.scope?.cancel()\n" +
			"                val scope = CoroutineScope(SupervisorJob() + dispatcher)\n" +
			"                val vm = ScrapeReviewViewModel(id, ids.joinToString(\",\"), search, songs, orchestrator, queue,\n" +
			"                    draftStore = drafts, lrcApiSettings = lrcApiSettings, workflowScope = scope)\n" +
			"                val activeSession = Session(id, scope, vm)\n" +
			"                active = activeSession\n" +
			"                scope.launch {\n" +
			"                    vm.state.collect { state ->\n" +
			"                        if (state is ScrapeReviewState.Success && !activeSession.saved.isCompleted) {\n" +
			"                            try {\n" +
			"                                onSaved(id)\n" +
			"                            } finally {\n" +
			"                                activeSession.saved.complete(Unit)\n" +
			"                            }\n" +
			"                        }\n" +
			"                    }\n" +
			"                }\n" +
			"            }\n" +
			"            val session = requireNotNull(active)\n" +
			"            val vm = session.vm\n" +
			"            val state = current(session)\n" +
			"            val review = state as? ScrapeReviewState.Review\n" +
			"            val output = HostApi.Review.reviewAction(\n" +
			"                body = body, state = state.stage(), revision = session.revision,\n" +
			"                matching = vm.aiState.value == ScrapeAiState.Matching, retrying = review?.retryingFailures,\n" +
			"                title = vm.keyword.value.title, review = if (gate.selection) payload(review) else JsonNull\n" +
			"            )\n" +
			"            output.error?.let { error(it) }\n" +
			"            output.keyword?.let(vm::updateKeywords)\n" +
			"            output.next?.let(vm::acceptSelection)\n" +
			"            when (action) {\n" +
			"                \"leave\" -> {\n" +
			"                    if (output.keyword != null) drafts.awaitPendingWrites(id)\n" +
			"                    session.scope.cancel()\n" +
			"                    active = null\n" +
			"                    return@withLock buildJsonObject {}\n" +
			"                }\n" +
			"                \"matchAi\" -> {\n" +
			"                    val input = HostApi.Review.aiInput(state = requireNotNull(review))\n" +
			"                    val seq = vm.beginAiMatching() ?: return@withLock snapshot(session)\n" +
			"                    return@withLock JsonObject(snapshot(session) + (\"matchInput\" to JsonObject(input + (\"seq\" to JsonPrimitive(seq)))))\n" +
			"                }\n" +
			"                \"lyricsPreview\" -> {\n" +
			"                    val index = gate.index\n" +
			"                    val items = requireNotNull(review).lyrics.items\n" +
			"                    val candidate = items.getOrNull(index) ?: HostNotice.LyricExpired.fail()\n" +
			"                    val preview = session.lyricPreviews.getOrNull(index)?.takeIf { session.lyrics === items }\n" +
			"                        ?: lyricsCandidatePreview(candidate)\n" +
			"                    return@withLock buildJsonObject { put(\"text\", preview.text ?: preview.snippet) }\n" +
			"                }\n" +
			"                else -> vm.executeAction(gate, output, lrcApiSettings, drafts)\n" +
			"            }\n" +
			"            snapshot(session)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun current(session: Session): ScrapeReviewState {\n" +
			"        val state = session.vm.state.value\n" +
			"        if (session.state !== state) {\n" +
			"            session.state = state\n" +
			"            session.revision = ++revision\n" +
			"        }\n" +
			"        return state\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun snapshot(session: Session): JsonObject {\n" +
			"        val draftWriteFailed = !drafts.awaitPendingWrites(session.id)\n" +
			"        val state = current(session)\n" +
			"        if (state is ScrapeReviewState.Success) session.saved.await()\n" +
			"        if (state is ScrapeReviewState.Review && session.lyrics !== state.lyrics.items) {\n" +
			"            session.lyrics = state.lyrics.items\n" +
			"            session.lyricPreviews = state.lyrics.items.map(::lyricsCandidatePreview)\n" +
			"        }\n" +
			"        val ai = session.vm.aiState.value\n" +
			"        val success = state as? ScrapeReviewState.Success\n" +
			"        val lrcApi = lrcApiSettings.readBaseUrl()\n" +
			"        return HostApi.Review.reviewSnapshot(\n" +
			"            revision = session.revision, songTitle = session.vm.currentSong?.title,\n" +
			"            keyword = session.vm.keyword.value, error = session.vm.applyError.value,\n" +
			"            draftWriteFailed = draftWriteFailed, lrcApi = lrcApi, matching = ai == ScrapeAiState.Matching,\n" +
			"            aiError = (ai as? ScrapeAiState.Failed)?.message, decision = (ai as? ScrapeAiState.Ready)?.decision,\n" +
			"            page = state.stage(), reason = (state as? ScrapeReviewState.Empty)?.reason,\n" +
			"            writtenId = session.vm.lastWrittenSongId, nextId = success?.nextSongId, coverSkipped = success?.coverSkipped,\n" +
			"            previews = if (state is ScrapeReviewState.Review) payload(session.lyricPreviews.map {\n" +
			"                mapOf(\"kind\" to it.kind, \"snippet\" to it.snippet)\n" +
			"            }) else JsonNull,\n" +
			"            diagnostics = session.vm.diagnostics.value, sources = session.vm.searchSources.value,\n" +
			"            state = when (state) {\n" +
			"                is ScrapeReviewState.Review -> payload(state)\n" +
			"                is ScrapeReviewState.Empty -> payload(state.failures)\n" +
			"                else -> JsonNull\n" +
			"            }\n" +
			"        )\n" +
			"    }\n" +
			"}\n",
	},
	"scripts": {
		"LxScriptRepository": "package com.muses.player.core.lxsdk\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"\n" +
			"import com.muses.player.core.lxsdk.crypto.LxCrypto\n" +
			"import com.muses.player.core.lxsdk.http.LxHttpClient\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import kotlinx.coroutines.CancellationException\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.async\n" +
			"import kotlinx.coroutines.awaitAll\n" +
			"import kotlinx.coroutines.channels.Channel\n" +
			"import kotlinx.coroutines.coroutineScope\n" +
			"import kotlinx.coroutines.launch\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withTimeoutOrNull\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"/**\n" +
			" * 已加载的音源脚本条目：脚本源码 + 元信息 + 运行中的引擎。\n" +
			" *\n" +
			" * 一个脚本可声明多个源（kw/kg/tx/wy/mg/local），故按 platform 建索引。\n" +
			" */\n" +
			"class LoadedLxScript(\n" +
			"    val scriptId: String,\n" +
			"    val source: String,\n" +
			") {\n" +
			"    private val loadMutex = Mutex()\n" +
			"    var engine: LxScriptEngine? = null\n" +
			"        private set\n" +
			"\n" +
			"    /** 加载失败时的错误信息（供 UI 展示「脚本不可用」） */\n" +
			"    var loadError: String? = null\n" +
			"        private set\n" +
			"\n" +
			"    /** 加载成功后的源声明 */\n" +
			"    val sources: Map<String, LxSourceDeclaration>\n" +
			"        get() = engine?.sources ?: emptyMap()\n" +
			"\n" +
			"    val meta: LxScriptMeta\n" +
			"        get() = engine?.meta ?: LxScriptMetaParser.parse(source)\n" +
			"\n" +
			"    suspend fun ensureLoaded(\n" +
			"        crypto: LxCrypto,\n" +
			"        httpClient: LxHttpClient,\n" +
			"        requestTimeoutMs: Long,\n" +
			"    ): Boolean = loadMutex.withLock {\n" +
			"        if (engine != null) return@withLock true\n" +
			"        hostAttempt({\n" +
			"            val e = LxScriptEngine(\n" +
			"                scriptSource = source,\n" +
			"                crypto = crypto,\n" +
			"                httpClient = httpClient,\n" +
			"                requestTimeoutMs = requestTimeoutMs,\n" +
			"            )\n" +
			"            e.load()\n" +
			"            engine = e\n" +
			"            loadError = null\n" +
			"            true\n" +
			"        }) { e ->\n" +
			"            loadError = HostNotice.ScriptLoad.detail(e)\n" +
			"            false\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun close() {\n" +
			"        runCatching { engine?.close() }\n" +
			"        engine = null\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/**\n" +
			" * 在线音源脚本仓库：管理多个洛雪脚本，按 platform 路由解析请求。\n" +
			" *\n" +
			" * 职责：\n" +
			" * - 持有已导入脚本列表（由上层持久化，仓库只关心运行态）；\n" +
			" * - 懒加载脚本引擎（首次用到某平台时才加载对应脚本，避免启动即拉起全部 QuickJS runtime）；\n" +
			" * - 按 platform 选择可用脚本并解析直链。\n" +
			" *\n" +
			" * 线程模型：脚本列表与索引变更经 [mutex] 串行化；引擎内部的并发由 [LxScriptEngine] 自身保证。\n" +
			" */\n" +
			"class LxScriptRepository(\n" +
			"    private val crypto: LxCrypto,\n" +
			"    private val httpClient: LxHttpClient = LxHttpClient(),\n" +
			"    private val requestTimeoutMs: Long = 15_000L,\n" +
			"    /**\n" +
			"     * 已导入脚本的来源（懒加载）。\n" +
			"     *\n" +
			"     * 首次真正用到仓库时才从此处拉取并登记，而**不是**在构造时 eager 读取——\n" +
			"     * 因为 Android 的 `PlatformDirs` 依赖 `initPlatformDirs(context)` 先执行，\n" +
			"     * 构造期读取会在 Koin 解析链早期抛错（实测崩溃）。\n" +
			"     *\n" +
			"     * @return (scriptId, 脚本源码) 列表；仅返回已启用的脚本\n" +
			"     */\n" +
			"    private val storedScriptsProvider: (suspend () -> List<Pair<String, String>>)? = null,\n" +
			") : ScriptMetadata() {\n" +
			"\n" +
			"    private val mutex = Mutex()\n" +
			"    private var synced = false\n" +
			"    private var scripts = listOf<LoadedLxScript>()\n" +
			"\n" +
			"    // 只在锁内切换实例，加载和实际请求均在锁外执行。\n" +
			"    private fun reconcile(mode: String, entries: List<Pair<String, String>>) {\n" +
			"        val incoming = entries.toMap()\n" +
			"        val plan = HostApi.Source.syncScripts(\n" +
			"            mode = mode, stored = entries.map { it.first }, running = scripts.map { it.scriptId },\n" +
			"            same = scripts.map { incoming[it.scriptId] == it.source },\n" +
			"        )\n" +
			"        val next = plan.keep.map(scripts::get) + plan.add.map { index ->\n" +
			"            val (id, source) = entries[index]\n" +
			"            LoadedLxScript(id, source)\n" +
			"        }\n" +
			"        plan.drop.forEach { scripts[it].close() }\n" +
			"        scripts = next\n" +
			"    }\n" +
			"\n" +
			"    suspend fun refreshFromStore() = mutex.withLock {\n" +
			"        val provider = storedScriptsProvider ?: return@withLock\n" +
			"        reconcile(\"refresh\", provider())\n" +
			"        synced = true\n" +
			"    }\n" +
			"\n" +
			"    suspend fun scripts(): List<LoadedLxScript> = mutex.withLock {\n" +
			"        if (!synced) {\n" +
			"            hostAttempt({\n" +
			"                storedScriptsProvider?.let { reconcile(\"register\", it()) }\n" +
			"                synced = true\n" +
			"            }) { _ ->\n" +
			"                // 目录暂时不可读时继续使用已登记的脚本，下一次查询重试。\n" +
			"            }\n" +
			"        }\n" +
			"        scripts.toList()\n" +
			"    }\n" +
			"\n" +
			"    suspend fun loadAll(exclude: Set<String> = emptySet()): List<LoadedLxScript> {\n" +
			"        val all = scripts()\n" +
			"        val snapshot = HostApi.Source.lxRuntimeLoad(\n" +
			"            stored = all.map { it.scriptId }, exclude = exclude,\n" +
			"        ).map(all::get)\n" +
			"        coroutineScope {\n" +
			"            snapshot.map { async { it.ensureLoaded(crypto, httpClient, requestTimeoutMs) } }.awaitAll()\n" +
			"        }\n" +
			"        return snapshot\n" +
			"    }\n" +
			"\n" +
			"    /** 导入预检使用独立的临时引擎。 */\n" +
			"    suspend fun validate(source: String): LxScriptDescriptor {\n" +
			"        val engine = LxScriptEngine(source, crypto, httpClient, requestTimeoutMs = requestTimeoutMs)\n" +
			"        return try { engine.load() } finally { engine.close() }\n" +
			"    }\n" +
			"\n" +
			"    /**\n" +
			"     * 当前可用于某平台的源声明（需已加载）。\n" +
			"     * 供 UI 提示「该平台当前由哪个脚本提供」；未加载时返回空。\n" +
			"     */\n" +
			"    suspend fun declarationsFor(platform: String): List<Pair<String, LxSourceDeclaration>> {\n" +
			"        val all = scripts()\n" +
			"        return HostApi.Source.lxRuntimeProviders(declarations = all.map { it.sources[platform] }, method = null).map { index ->\n" +
			"            val script = all[index]\n" +
			"            (script.meta.name ?: script.scriptId) to script.sources.getValue(platform)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun register(scriptId: String, source: String) = mutex.withLock {\n" +
			"        reconcile(\"register\", listOf(scriptId to source))\n" +
			"    }\n" +
			"\n" +
			"    suspend fun unregister(scriptId: String) = mutex.withLock {\n" +
			"        reconcile(\"remove\", listOf(scriptId to \"\"))\n" +
			"    }\n" +
			"\n" +
			"    suspend fun clear() = mutex.withLock { close() }\n" +
			"\n" +
			"    /**\n" +
			"     * 解析直链。\n" +
			"     *\n" +
			"     * 路由策略：所选音质优先，同档位跨脚本并行寻找可用地址，全部失败后降档。\n" +
			"     * 找不到可用脚本时抛 [LxResolveException]（上层转成用户可读文案）。\n" +
			"     */\n" +
			"    suspend fun resolveMusicUrl(\n" +
			"        platform: String,\n" +
			"        musicInfoJson: String,\n" +
			"        quality: LxQuality? = null,\n" +
			"    ): String = resolveMusicUrlInfo(platform, musicInfoJson, quality).url\n" +
			"\n" +
			"    /** 返回实际请求档位。默认只降档；跨平台逐档调用时用 [exactQuality] 禁止内部提前降档。 */\n" +
			"    suspend fun resolveMusicUrlInfo(\n" +
			"        platform: String,\n" +
			"        musicInfoJson: String,\n" +
			"        quality: LxQuality? = null,\n" +
			"        @Suppress(\"UNUSED_PARAMETER\") downloadFallback: Boolean = false,\n" +
			"        acceptUrl: suspend (String) -> Boolean = { true },\n" +
			"        exactQuality: Boolean = false,\n" +
			"    ): LxMusicUrl {\n" +
			"        val candidates = loadAll()\n" +
			"        if (candidates.isEmpty()) throw LxResolveException(HostApi.Download.routeEmpty())\n" +
			"        val plan = HostApi.Download.routePlan(requested = (quality ?: LxQuality.DEFAULT).key, platform = platform, exact = exactQuality,\n" +
			"            sources = candidates.map { it.routeSource(platform) })\n" +
			"        val failures = plan.failures.toMutableList()\n" +
			"        for (group in plan.groups) {\n" +
			"            val level = group.quality?.let { requireNotNull(LxQuality.fromKey(it)) }\n" +
			"            val attempts = group.attempts.map(candidates::get)\n" +
			"            suspend fun resolve(script: LoadedLxScript) =\n" +
			"                requireNotNull(script.engine).getMusicUrl(platform, level, musicInfoJson).takeIf { acceptUrl(it.url) }\n" +
			"\n" +
			"            if (level == null) {\n" +
			"                for (candidate in attempts) resolve(candidate)?.let { return it }\n" +
			"            } else {\n" +
			"                race(attempts, failures) { resolve(it)?.copy(quality = level) }?.let { return it }\n" +
			"            }\n" +
			"        }\n" +
			"        throw resolutionError(platform, \"解析播放地址\", failures)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun race(\n" +
			"        scripts: List<LoadedLxScript>, failures: MutableList<String>,\n" +
			"        fetch: suspend (LoadedLxScript) -> LxMusicUrl?,\n" +
			"    ): LxMusicUrl? = coroutineScope {\n" +
			"        val responses = Channel<Pair<LxMusicUrl?, String?>>(scripts.size)\n" +
			"        val jobs = scripts.map { script ->\n" +
			"            launch(Dispatchers.Default) {\n" +
			"                var resolved: LxMusicUrl? = null\n" +
			"                var failure: String? = null\n" +
			"                try {\n" +
			"                    resolved = withTimeoutOrNull(requestTimeoutMs) { fetch(script) }\n" +
			"                } catch (e: CancellationException) { throw e }\n" +
			"                catch (e: Exception) { failure = \"${script.displayName}: ${e.message}\" }\n" +
			"                finally { responses.trySend(resolved to failure) }\n" +
			"            }\n" +
			"        }\n" +
			"        try {\n" +
			"            repeat(scripts.size) {\n" +
			"                val (result, error) = responses.receive()\n" +
			"                if (error != null) failures.add(error)\n" +
			"                if (result != null) return@coroutineScope result\n" +
			"            }\n" +
			"            null\n" +
			"        } finally {\n" +
			"            jobs.forEach { it.cancel() }\n" +
			"            responses.close()\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    override suspend fun <T> routeToEngine(\n" +
			"        platform: String,\n" +
			"        action: LxAction,\n" +
			"        what: String,\n" +
			"        call: suspend (LxScriptEngine) -> T,\n" +
			"    ): T {\n" +
			"        val candidates = scripts()\n" +
			"        if (candidates.isEmpty()) throw LxResolveException(HostApi.Download.routeEmpty())\n" +
			"        val failures = mutableListOf<String>()\n" +
			"        for (script in candidates) {\n" +
			"            script.ensureLoaded(crypto, httpClient, requestTimeoutMs)\n" +
			"            val plan = HostApi.Download.routeSource(source = script.routeSource(platform), method = action.key)\n" +
			"            plan.failure?.let(failures::add)\n" +
			"            if (!plan.enabled) continue\n" +
			"            val engine = script.engine ?: continue\n" +
			"            hostAttempt({ return call(engine) }) { e -> failures += \"${plan.name}: ${e.message}\" }\n" +
			"        }\n" +
			"        throw resolutionError(platform, \"获取$what\", failures)\n" +
			"    }\n" +
			"\n" +
			"    fun close() {\n" +
			"        scripts.forEach { it.close() }\n" +
			"        scripts = emptyList()\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"/** 解析失败（上层转用户可读文案，不直接透出） */\n" +
			"class LxResolveException(message: String, cause: Throwable? = null) : Exception(message, cause)\n" +
			"\n" +
			"private fun resolutionError(platform: String, action: String, failures: List<String>) =\n" +
			"    LxResolveException(HostApi.Download.routingResolution(platform = platform, operation = action, failures = failures))\n" +
			"\n" +
			"private val LoadedLxScript.displayName get() = meta.name ?: scriptId\n" +
			"private fun LoadedLxScript.routeSource(platform: String) = RouteSource(displayName, loadError, sources[platform])\n" +
			"internal fun LoadedLxScript.runtimeRow() = sources.let {\n" +
			"    ScriptRow(scriptId, loadError, it.keys.toList(), it.values.toList())\n" +
			"}\n" +
			"\n" +
			"suspend fun LxScriptRepository.musicPlatforms() = HostApi.Download.routePlatforms(loadAll().map { it.runtimeRow() })\n",
		"LxScriptEngine": "package com.muses.player.core.lxsdk\n" +
			"import com.muses.player.core.scrape.*\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.dokar.quickjs.QuickJs\n" +
			"import com.dokar.quickjs.evaluate\n" +
			"import com.muses.player.core.lxsdk.crypto.LxCrypto\n" +
			"import com.muses.player.core.lxsdk.http.LxHttpClient\n" +
			"import kotlinx.coroutines.CompletableDeferred\n" +
			"import kotlinx.coroutines.Dispatchers\n" +
			"import kotlinx.coroutines.sync.Mutex\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import kotlinx.coroutines.withTimeout\n" +
			"import kotlinx.coroutines.flow.MutableStateFlow\n" +
			"import kotlinx.coroutines.flow.update\n" +
			"import kotlinx.serialization.json.Json\n" +
			"import kotlin.math.abs\n" +
			"\n" +
			"/**\n" +
			" * 洛雪自定义音源脚本引擎。\n" +
			" *\n" +
			" * 一个实例 = 一份脚本 = 一个长生命周期 QuickJS runtime（spike 结论：DSL 形式每次新建\n" +
			" * runtime 会丢 handler，必须持有实例并跨请求复用）。\n" +
			" *\n" +
			" * 生命周期：\n" +
			" * ```\n" +
			" * val engine = LxScriptEngine(scriptSource)\n" +
			" * val descriptor = engine.load()      // 加载 + inited，拿到源声明\n" +
			" * val url = engine.getMusicUrl(\"kw\", LxQuality.Q_320K, \"\"\"{\"songid\":123}\"\"\")\n" +
			" * engine.close()\n" +
			" * ```\n" +
			" *\n" +
			" * 线程模型：QuickJS 实例**不可并发访问**（同一 runtime 内多次 evaluate 会相互干扰），\n" +
			" * 故所有 evaluate 经 [evalMutex] 串行化。HTTP 请求在锁外等待，不阻塞其它调用。\n" +
			" */\n" +
			"class LxScriptEngine(\n" +
			"    private val scriptSource: String,\n" +
			"    private val crypto: LxCrypto,\n" +
			"    private val httpClient: LxHttpClient = LxHttpClient(),\n" +
			"    private val json: Json = LxJson,\n" +
			"    /** 单次请求等待脚本返回的超时（脚本可能挂死，必须兜底） */\n" +
			"    private val requestTimeoutMs: Long = 15_000L,\n" +
			"    /**\n" +
			"     * 脚本 console 输出回调（level = log/info/warn/error/debug）。\n" +
			"     * 洛雪脚本大量用 console.log 排错，透出日志是排查「脚本静默失败」的关键。\n" +
			"     */\n" +
			"    private val onScriptLog: ((level: String, message: String) -> Unit)? = null,\n" +
			") : ScriptActions() {\n" +
			"    private companion object {\n" +
			"        // QuickJS JNI 初始化会替换进程共享的 Java 类引用，多个 runtime 同时创建会触发\n" +
			"        // DeleteGlobalRef 崩溃。仅串行创建，脚本加载和网络解析仍可并行。\n" +
			"        val runtimeCreationMutex = Mutex()\n" +
			"    }\n" +
			"\n" +
			"    private var js: QuickJs? = null\n" +
			"    private var descriptor: LxScriptDescriptor? = null\n" +
			"    private val initialized = CompletableDeferred<LxScriptDescriptor>()\n" +
			"    private var closed = false\n" +
			"\n" +
			"    /** QuickJS 实例互斥：同 runtime 不可并发 evaluate */\n" +
			"    private val evalMutex = Mutex()\n" +
			"\n" +
			"    /** 并发请求的结果槽位（key = 槽位名） */\n" +
			"    private val pendingResults = MutableStateFlow<Map<String, CompletableDeferred<String?>>>(emptyMap())\n" +
			"\n" +
			"    /** 脚本元信息（解析自源码头部注释；加载前后均可读） */\n" +
			"    val meta: LxScriptMeta by lazy { LxScriptMetaParser.parse(scriptSource) }\n" +
			"\n" +
			"    /** 加载后的源声明；未加载时为 null */\n" +
			"    val sources: Map<String, LxSourceDeclaration>? get() = descriptor?.sources\n" +
			"\n" +
			"    /**\n" +
			"     * 加载并初始化脚本。\n" +
			"     *\n" +
			"     * @throws LxException.ScriptInitFailed 脚本语法错误，或未在初始化期发送 `inited` 事件\n" +
			"     */\n" +
			"    suspend fun load(): LxScriptDescriptor {\n" +
			"        checkNotClosed()\n" +
			"        if (descriptor != null) return descriptor!!\n" +
			"\n" +
			"        val instance = runtimeCreationMutex.withLock { QuickJs.create(Dispatchers.Default) }\n" +
			"        instance.evaluationTimeoutMillis = requestTimeoutMs\n" +
			"        js = instance\n" +
			"        try {\n" +
			"            instance.bindScript(httpClient, crypto, onScriptLog, { pendingResults.value[it] }) { payload ->\n" +
			"                val ready = parseInited(payload)\n" +
			"                descriptor = ready\n" +
			"                initialized.complete(ready)\n" +
			"            }\n" +
			"            instance.evaluate<Any?>(HostApi.Source.lxBoot(raw = scriptSource))\n" +
			"            withTimeout(requestTimeoutMs) {\n" +
			"                instance.evaluate<Any?>(scriptSource, filename = \"lx-source.js\")\n" +
			"                initialized.await()\n" +
			"            }\n" +
			"            return descriptor ?: throw LxException.ScriptInitFailed(HostApi.Source.lxRuntimeInitMissing(missing = true))\n" +
			"        } catch (e: Exception) {\n" +
			"            runCatching { instance.close() }\n" +
			"            js = null\n" +
			"            val timeout = e is kotlinx.coroutines.TimeoutCancellationException\n" +
			"            if (e is LxException || e is kotlinx.coroutines.CancellationException && !timeout) throw e\n" +
			"            throw LxException.ScriptInitFailed(HostApi.Source.lxRuntimeInit(timeout = timeout, reason = e.message), e)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun close() {\n" +
			"        if (closed) return\n" +
			"        closed = true\n" +
			"        runCatching { js?.close() }\n" +
			"        js = null\n" +
			"    }\n" +
			"\n" +
			"    // ── 内部实现 ──\n" +
			"\n" +
			"    /**\n" +
			"     * 统一的 request 调用：校验声明 → 序列化 payload → JS 侧 await → 等待回填。\n" +
			"     *\n" +
			"     * 关键（spike §4.3）：`evaluate()` 不会 await 脚本的 async IIFE，\n" +
			"     * 故用「JS 侧完成后回调 binding + Kotlin CompletableDeferred」取回结果。\n" +
			"     */\n" +
			"    override suspend fun request(\n" +
			"        action: String, platform: String, rawInfo: String, quality: LxQuality?,\n" +
			"    ): String? {\n" +
			"        checkNotClosed()\n" +
			"        val desc = descriptor ?: throw LxException.ScriptInitFailed(HostNotice.ScriptNotLoaded.text)\n" +
			"\n" +
			"        val slotKey = \"$action-${nextSlotId()}\"\n" +
			"        val command = HostApi.Source.lxRuntimeInvoke(\n" +
			"            actions = desc.sources[platform]?.actions,\n" +
			"            method = action,\n" +
			"            platform = platform,\n" +
			"            raw = rawInfo,\n" +
			"            quality = quality?.key,\n" +
			"            slot = slotKey,\n" +
			"        )\n" +
			"        val script = command.script\n" +
			"            ?: throw LxException.UnsupportedRequest(requireNotNull(command.error))\n" +
			"        val deferred = CompletableDeferred<String?>()\n" +
			"        pendingResults.update { it + (slotKey to deferred) }\n" +
			"\n" +
			"        try {\n" +
			"            val instance = js ?: throw LxException.Closed()\n" +
			"            evalMutex.withLock {\n" +
			"                instance.evaluate<Any?>(script)\n" +
			"            }\n" +
			"            // 超时兜底：脚本挂死时不能无限等待\n" +
			"            val raw = try {\n" +
			"                withTimeout(requestTimeoutMs) { deferred.await() }\n" +
			"            } catch (e: kotlinx.coroutines.TimeoutCancellationException) {\n" +
			"                throw LxException.Timeout(\n" +
			"                    \"$action 请求超时（${requestTimeoutMs}ms），源 '$platform' 无响应\",\n" +
			"                )\n" +
			"            }\n" +
			"            if (raw.isNullOrBlank()) return null\n" +
			"            return HostApi.Source.lxResponse(method = action, raw = raw)\n" +
			"        } finally {\n" +
			"            pendingResults.update { it - slotKey }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private fun parseInited(payloadJson: String?) = LxScriptDescriptor(meta, HostApi.Source.lxDescriptor(raw = payloadJson))\n" +
			"\n" +
			"    private fun checkNotClosed() {\n" +
			"        if (closed) throw LxException.Closed()\n" +
			"    }\n" +
			"\n" +
			"    private var slotCounter = 0\n" +
			"    private val slotLock = Any()\n" +
			"    private fun nextSlotId(): Int = synchronized(slotLock) { abs(++slotCounter) }\n" +
			"}\n" +
			"\n" +
			"/** 洛雪源返回结构不稳定，统一用宽松 Json 配置 */\n" +
			"internal val LxJson: Json = Json {\n" +
			"    ignoreUnknownKeys = true\n" +
			"    isLenient = true\n" +
			"    explicitNulls = false\n" +
			"}\n",
	},
	"shell": {
		"DownloadManager": "package com.muses.player.download\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.hostAttempt\n" +
			"import com.muses.player.core.scrape.hostOptional\n" +
			"import com.muses.player.core.scrape.NativeApi\n" +
			"import com.muses.player.core.media.scanner.*\n" +
			"import com.muses.player.core.model.online.encode\n" +
			"import com.muses.player.core.model.online.parseOnlineTrack\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"import com.muses.player.core.scrape.http.readCoverBytes\n" +
			"import kotlinx.serialization.json.*\n" +
			"import com.muses.player.core.data.repository.CredentialsRepository\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.data.repository.SongRepository\n" +
			"import com.muses.player.core.data.repository.SourceRepository\n" +
			"import com.muses.player.core.data.log.ErrorLogStore\n" +
			"import com.muses.player.core.download.DownloadQueueStore\n" +
			"import com.muses.player.core.lxsdk.LxQuality\n" +
			"import com.muses.player.core.lxsdk.musicPlatforms\n" +
			"import com.muses.player.core.lxsdk.LxScriptRepository\n" +
			"import com.muses.player.core.lyrics.LyricsMatcher\n" +
			"import com.muses.player.core.lyrics.matchDocument\n" +
			"import com.muses.player.core.lyrics.parser.LxLyricParser\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.download.*\n" +
			"import com.muses.player.core.model.online.OnlineTrackMetadataResolver\n" +
			"import com.muses.player.core.model.online.OnlineTrackRef\n" +
			"import com.muses.player.core.model.online.OnlineTrackCandidateProvider\n" +
			"import com.muses.player.core.model.online.expectedDurationMs\n" +
			"import com.muses.player.core.scrape.ports.JaudiotaggerTagPort\n" +
			"import com.muses.player.core.scrape.ports.TagPort\n" +
			"import java.io.File\n" +
			"import java.util.UUID\n" +
			"import java.util.concurrent.TimeUnit\n" +
			"import kotlinx.coroutines.*\n" +
			"import kotlinx.coroutines.flow.*\n" +
			"import kotlinx.coroutines.sync.withLock\n" +
			"import okhttp3.*\n" +
			"import okhttp3.HttpUrl.Companion.toHttpUrl\n" +
			"\n" +
			"class DownloadManager(\n" +
			"    private val store: DownloadQueueStore,\n" +
			"    private val settings: SettingsRepository,\n" +
			"    private val sources: SourceRepository,\n" +
			"    private val credentials: CredentialsRepository,\n" +
			"    private val songs: SongRepository,\n" +
			"    private val lx: LxScriptRepository,\n" +
			"    private val metadata: OnlineTrackMetadataResolver,\n" +
			"    private val lyricsMatcher: LyricsMatcher?,\n" +
			"    private val storage: DownloadStorage,\n" +
			"    private val transfer: suspend (ByteArray) -> ByteArray,\n" +
			"    /**\n" +
			"     * 单次「解析直链」的等待上限。\n" +
			"     * 音源脚本引擎在极端情况下会卡住不再回调（实测：脚本后端超时后，后续请求一直停在准备下载），\n" +
			"     * 这里兜一道硬上限，让任务落到「失败 + 可重试」，而不是永远转圈。\n" +
			"     */\n" +
			"    private val resolveTimeoutMs: Long = 120_000L,\n" +
			"    private val scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO),\n" +
			"    private val client: OkHttpClient = OkHttpClient.Builder().connectTimeout(30, TimeUnit.SECONDS).readTimeout(60, TimeUnit.SECONDS).callTimeout(10, TimeUnit.MINUTES).build(),\n" +
			"    private val runningChanged: (Boolean) -> Unit = {},\n" +
			"    private val urlProbe: com.muses.player.core.model.online.OnlinePlayableUrlProbe? = null,\n" +
			"    private val errorLog: ErrorLogStore? = null,\n" +
			"    private val candidateProvider: OnlineTrackCandidateProvider? = null,\n" +
			"    private val resolveAudio: (suspend (OnlineTrackRef, LxQuality) -> com.muses.player.core.lxsdk.LxMusicUrl)? = null,\n" +
			"    private val uploadConfirmDelayMs: Long = 30_000L,\n" +
			"    private val uploadCommitTimeoutMs: Long = 120_000L,\n" +
			"    private val tagPort: TagPort = JaudiotaggerTagPort,\n" +
			"    private val scrapeUploads: com.muses.player.core.scrape.writeback.PendingScrapeUploads? = null,\n" +
			"    private val scrapeUploadClient: com.muses.player.core.webdav.WebDavClient? = null,\n" +
			"    private val uploadedAudioInvalidator: com.muses.player.core.scrape.writeback.UploadedAudioInvalidator? = null,\n" +
			"    private val scrapeQueueStore: com.muses.player.core.scrape.queue.ScrapeQueueStore? = null,\n" +
			"    private val notify: (String) -> Unit = {},\n" +
			") {\n" +
			"    val pendingScrapeUploads = scrapeUploads?.tasks ?: MutableStateFlow(emptyList<com.muses.player.core.scrape.writeback.PendingScrapeUpload>())\n" +
			"    val uploadingScrapeId = scrapeUploads?.uploading ?: MutableStateFlow<String?>(null)\n" +
			"    private val scrapeRetryLock = kotlinx.coroutines.sync.Mutex()\n" +
			"    @Volatile private var scrapeRunning = false\n" +
			"    private val scrapeJobs = java.util.concurrent.ConcurrentHashMap.newKeySet<Job>()\n" +
			"    private val scheduledScrape = mutableSetOf<String>()\n" +
			"\n" +
			"    fun scheduledScrapeUploadIds(): Set<String> = synchronized(scrapeJobs) { scheduledScrape.toSet() }\n" +
			"\n" +
			"    fun retryScrapeUploads(ids: Set<String>): Job = synchronized(scrapeJobs) {\n" +
			"        val requested = HostApi.Download.downloadRetry(requested = ids, scheduled = scheduledScrape)\n" +
			"        if (requested.isEmpty()) return@synchronized CompletableDeferred(Unit)\n" +
			"        scheduledScrape.addAll(requested)\n" +
			"        val job = scope.launch(start = CoroutineStart.LAZY) {\n" +
			"            scrapeRetryLock.withLock {\n" +
			"                val queue = scrapeUploads ?: return@launch\n" +
			"                val client = scrapeUploadClient?.newSession() ?: return@launch\n" +
			"                try { runningChanged(true) } catch (_: Exception) {\n" +
			"                    val message = HostNotice.UploadStart.text\n" +
			"                    requested.forEach { queue.reportError(it, message) }\n" +
			"                    notify(message)\n" +
			"                    return@launch\n" +
			"                }\n" +
			"                scrapeRunning = true\n" +
			"                try {\n" +
			"                    for (task in queue.tasks.value.filter { it.id in requested }) {\n" +
			"                        hostAttempt({\n" +
			"                            val source = sources.getSource(task.sourceId)\n" +
			"                            val problem = HostApi.Download.downloadMetaUpload(\n" +
			"                                server = source,\n" +
			"                                original = task.sourceUrl,\n" +
			"                                url = task.url,\n" +
			"                            )\n" +
			"                            check(problem.isEmpty()) { problem }\n" +
			"                            val password = credentials.getPassword(task.sourceId) ?: HostNotice.WebdavPassword.fail()\n" +
			"                            client.authenticate(requireNotNull(source).username.orEmpty(), password)\n" +
			"                            if (queue.upload(task, client, ::completeScrapeUpload)) notify(\"${task.title} 已上传\")\n" +
			"                        }) { e -> queue.reportError(task.id, HostNotice.UploadFailed.detail(e)) }\n" +
			"                    }\n" +
			"                } finally {\n" +
			"                    scrapeRunning = false\n" +
			"                    if (batch?.isActive != true) runningChanged(false)\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"        scrapeJobs.add(job)\n" +
			"        job.invokeOnCompletion {\n" +
			"            synchronized(scrapeJobs) {\n" +
			"                scheduledScrape.removeAll(requested)\n" +
			"                scrapeJobs.remove(job)\n" +
			"            }\n" +
			"        }\n" +
			"        job.start()\n" +
			"        job\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun completeScrapeUpload(task: com.muses.player.core.scrape.writeback.PendingScrapeUpload) {\n" +
			"        val song = songs.getSong(task.songId)\n" +
			"        if (song != null && song.sourceId == task.sourceId) {\n" +
			"            songs.upsert(HostApi.Storage.davComplete(song = song, changes = task.metadata))\n" +
			"            uploadedAudioInvalidator?.invalidate(song.path)\n" +
			"            scrapeQueueStore?.remove(listOf(song.id))\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun exportScrapeUploadFile(id: String) {\n" +
			"        val queue = requireNotNull(scrapeUploads) { HostNotice.UploadQueue.text }\n" +
			"        queue.exportCopy(id) { audio -> storage.save(listOf(audio), DownloadTarget()) { _, _ -> } }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun exportDownloadFile(id: String) {\n" +
			"        val task = currentTasks().firstOrNull { it.id == id }\n" +
			"        HostApi.Download.downloadExport(found = task != null, busy = task?.status?.active, scheduled = id in scheduledTaskIds(),\n" +
			"            path = task?.localAudioPath)?.let { error(it) }\n" +
			"        storage.save(listOf(verifiedAudio(requireNotNull(task), null)), DownloadTarget()) { _, _ -> }\n" +
			"    }\n" +
			"\n" +
			"    private fun verifiedAudio(task: DownloadTask, directory: File?): File {\n" +
			"        val path = requireNotNull(task.localAudioPath)\n" +
			"        HostApi.Download.verifyDownload(file = path, directory = directory?.absolutePath, expected = task.localAudioHash)?.let { error(it) }\n" +
			"        return File(path)\n" +
			"    }\n" +
			"\n" +
			"    private val webDavClient = client.newBuilder().protocols(listOf(Protocol.HTTP_1_1))\n" +
			"        // PUT 可能已经落盘，断连后先核验；禁止底层在未确认结果时自动重发。\n" +
			"        .retryOnConnectionFailure(false)\n" +
			"        // 文件查询与核验不沿用上传的长等待，避免一次 HEAD / GET 阻塞队列 15 分钟。\n" +
			"        .readTimeout(60, TimeUnit.SECONDS).writeTimeout(60, TimeUnit.SECONDS)\n" +
			"        .callTimeout(90, TimeUnit.SECONDS).build()\n" +
			"    private val ready = scope.async { store.recoverInterrupted() }\n" +
			"    val tasks = store.tasks\n" +
			"    internal suspend fun awaitReady() { ready.await() }\n" +
			"\n" +
			"    suspend fun currentTasks(): List<DownloadTask> {\n" +
			"        ready.await()\n" +
			"        return store.load()\n" +
			"    }\n" +
			"    suspend fun saveDefaultTarget(target: DownloadTarget) = store.setDefaultTarget(target)\n" +
			"    suspend fun currentDefaultTarget(): DownloadTarget = store.defaultTarget.first()\n" +
			"    suspend fun currentSources() = sources.observeSources().first()\n" +
			"\n" +
			"    private var batch: Job? = null\n" +
			"    internal suspend fun startFavorites(plan: com.muses.player.core.download.FavoriteBatch): Int {\n" +
			"        ready.await()\n" +
			"        val tasks = store.commitFavorites(plan) ?: return -1\n" +
			"        start(tasks.keys, currentDefaultTarget(), tasks).join()\n" +
			"        return tasks.size\n" +
			"    }\n" +
			"\n" +
			"    private var active: Job? = null\n" +
			"    private var activeId: String? = null\n" +
			"    private var pendingStarts = emptyList<String>()\n" +
			"    private val schedulerLock = Any()\n" +
			"    fun scheduledTaskIds(): Set<String> = synchronized(schedulerLock) {\n" +
			"        pendingStarts.toSet() + listOfNotNull(activeId)\n" +
			"    }\n" +
			"    private val duplicatePromptLock = kotlinx.coroutines.sync.Mutex()\n" +
			"    private val duplicatePromptState = MutableStateFlow<DownloadLibraryDuplicate?>(null)\n" +
			"    val libraryDuplicatePrompt = duplicatePromptState.asStateFlow()\n" +
			"    private val duplicateResponses = java.util.concurrent.ConcurrentHashMap<String, CompletableDeferred<Boolean>>()\n" +
			"\n" +
			"    fun respondToLibraryDuplicate(id: String, proceed: Boolean) {\n" +
			"        duplicateResponses[id]?.complete(proceed)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun confirmLibraryDuplicate(song: Song, quality: String): Boolean = duplicatePromptLock.withLock {\n" +
			"        val matches = hostAttempt({ songs.duplicates(song) }) { e -> throw IllegalStateException(HostNotice.DuplicateCheck.text, e) }\n" +
			"        if (matches.isEmpty()) return@withLock true\n" +
			"        val prompt = DownloadLibraryDuplicate(UUID.randomUUID().toString(), song, quality, matches)\n" +
			"        val response = CompletableDeferred<Boolean>()\n" +
			"        duplicateResponses[prompt.id] = response\n" +
			"        duplicatePromptState.value = prompt\n" +
			"        try { response.await() }\n" +
			"        finally {\n" +
			"            duplicatePromptState.value = null\n" +
			"            duplicateResponses.remove(prompt.id)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun enqueueSong(song: Song): String {\n" +
			"        ready.await()\n" +
			"        if (parseOnlineTrack(song.path) == null) return HostNotice.UnsupportedDownload.text\n" +
			"        // 已经下过、且文件还在的曲子不再重复入队；文件已被删掉则替换旧记录重新下\n" +
			"        val existing = store.load().firstOrNull { it.track.id == song.id }\n" +
			"        val quality = settings.downloadPreferredQuality.first()\n" +
			"        val exists = existing?.status == DownloadStatus.COMPLETED && savedDownloadStillExists(existing)\n" +
			"        HostApi.Library.queueEnqueue(\n" +
			"            status = existing?.status?.name,\n" +
			"            exists = exists,\n" +
			"            rank = LxQuality.fromKey(quality)?.rank ?: 0,\n" +
			"            previous = existing?.let { LxQuality.fromKey(it.quality)?.rank } ?: 0,\n" +
			"        )?.let { return it }\n" +
			"        val replacement = DownloadTask(UUID.randomUUID().toString(), song.downloadTrack(), quality)\n" +
			"        return store.enqueueOrReplace(replacement, existing?.id)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun savedDownloadStillExists(task: DownloadTask): Boolean {\n" +
			"        val location = task.savedLocation ?: return false\n" +
			"        val servers = if (location.startsWith(\"http\")) currentSources() else emptyList()\n" +
			"        val index = HostApi.Download.downloadSaved(location = location, id = task.target?.sourceId, servers = servers)\n" +
			"        val source = when (index) {\n" +
			"            -3 -> return false\n" +
			"            -2 -> return storage.exists(task)\n" +
			"            -1 -> return true\n" +
			"            else -> servers[index]\n" +
			"        }\n" +
			"        val authorization = Credentials.basic(source.username.orEmpty(), credentials.getPassword(source.id).orEmpty())\n" +
			"        return runCatching {\n" +
			"            network(Request.Builder().url(location.toHttpUrl()).header(\"Authorization\", authorization).head().build(), webDavClient) { response ->\n" +
			"                !HostApi.Download.downloadMissing(response.code)\n" +
			"            }\n" +
			"        }.getOrDefault(true)\n" +
			"    }\n" +
			"\n" +
			"    fun start(requested: Set<String>, defaultTarget: DownloadTarget, expected: Map<String, String>? = null) = scope.launch {\n" +
			"        ready.await()\n" +
			"        val ids = store.transition(\"start\", ids = { requested }, expected = expected, target = defaultTarget)\n" +
			"        if (ids.isEmpty()) return@launch\n" +
			"        synchronized(schedulerLock) {\n" +
			"            val schedule = HostApi.Download.scheduleAdd(pending = pendingStarts, requested = ids, running = batch?.isActive == true)\n" +
			"            pendingStarts = schedule.pending\n" +
			"            if (!schedule.launch) return@synchronized\n" +
			"            try { runningChanged(true) } catch (_: Exception) {\n" +
			"                pendingStarts = emptyList()\n" +
			"                notify(HostNotice.DownloadService.text)\n" +
			"                return@synchronized\n" +
			"            }\n" +
			"            batch = scope.launch {\n" +
			"                while (true) {\n" +
			"                    val rows = store.load()\n" +
			"                    val next = synchronized(schedulerLock) {\n" +
			"                        val step = HostApi.Download.scheduleNext(pending = pendingStarts, ids = rows.map { it.id }, statuses = rows.map { it.status }, uploading = scrapeRunning)\n" +
			"                        pendingStarts = step.pending\n" +
			"                        val task = rows.getOrNull(step.index)\n" +
			"                        if (task == null) {\n" +
			"                            batch = null\n" +
			"                            if (step.stop) runningChanged(false)\n" +
			"                            null\n" +
			"                        } else {\n" +
			"                            activeId = task.id\n" +
			"                            launch(start = CoroutineStart.LAZY) { scrapeRetryLock.withLock { execute(task) } }\n" +
			"                                .also { active = it }\n" +
			"                        }\n" +
			"                    } ?: break\n" +
			"                    next.join()\n" +
			"                    synchronized(schedulerLock) { if (active === next) { activeId = null; active = null } }\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    fun pause(id: String? = null) = scope.launch {\n" +
			"        ready.await()\n" +
			"        if (id == null) scrapeJobs.toList().forEach { it.cancel() }\n" +
			"        val stopping = synchronized(schedulerLock) {\n" +
			"            val step = HostApi.Download.schedulePause(pending = pendingStarts, active = activeId, id = id)\n" +
			"            pendingStarts = step.pending\n" +
			"            if (step.cancel) active?.also { it.cancel() } else null\n" +
			"        }\n" +
			"        stopping?.join()\n" +
			"        store.pause(id)\n" +
			"    }\n" +
			"\n" +
			"    fun remove(id: String) = scope.launch {\n" +
			"        pause(id).join()\n" +
			"        store.update { it.filterNot { task -> task.id == id } }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun configureTask(id: String, target: DownloadTarget? = null, quality: String? = null): Boolean {\n" +
			"        ready.await()\n" +
			"        return id in store.transition(\"configure\", id, ::scheduledTaskIds, target = target, quality = quality)\n" +
			"    }\n" +
			"\n" +
			"    private val transitions = DownloadTransitions(store)\n" +
			"\n" +
			"    private suspend fun effectiveTarget(preferred: DownloadTarget?): DownloadTarget {\n" +
			"        // MyGo 可直接更新曲库，保存前重新查询，避免使用上次订阅的旧音源。\n" +
			"        val available = currentSources()\n" +
			"        val configured = currentDefaultTarget()\n" +
			"        return HostApi.Download.destinationEffective(\n" +
			"            preferred = preferred,\n" +
			"            configured = configured,\n" +
			"            sources = available,\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun execute(task: DownloadTask) {\n" +
			"        try {\n" +
			"            transitions.taskBegin(task.id)\n" +
			"            val preparation = HostApi.Download.prepareDownload(task.summary())\n" +
			"            preparation.error?.let { error(it) }\n" +
			"            if (!preparation.cached && !confirmLibraryDuplicate(task.track.toSong(), task.quality)) {\n" +
			"                transitions.taskDecline(task.id)\n" +
			"                return\n" +
			"            }\n" +
			"            val directory = File(storage.stagingDirectory, task.id).apply { mkdirs() }\n" +
			"            val scratch = File(directory, \"audio.part\")\n" +
			"            val warnings = preparation.warnings.toMutableList()\n" +
			"            val (audio, lyrics) = if (preparation.cached) {\n" +
			"                val file = verifiedAudio(task, directory)\n" +
			"                validateAudioDuration(file, task.track)\n" +
			"                if (preparation.rate) rate(task, file, warnings)\n" +
			"                file to task.localLyrics\n" +
			"            } else prepareAudio(task, requireNotNull(preparation.ref), scratch, warnings)\n" +
			"\n" +
			"            val target = effectiveTarget(task.target)\n" +
			"            val total = audio.length()\n" +
			"            val destination = HostApi.Download.transferDestination(task = task.summary(), target = target, total = total)\n" +
			"            destination.warning?.let(warnings::add)\n" +
			"            transitions.taskTransfer(task.id, target = target, total = total, warnings = warnings)\n" +
			"            val files = listOf(audio)\n" +
			"            val uploaded = if (destination.upload) upload(files, target, task.id, destination.recover) else null\n" +
			"            withContext(NonCancellable) {\n" +
			"                val saved = uploaded ?: storage.save(files, target) { bytes, size ->\n" +
			"                    transitions.taskSavedBytes(task.id, bytes = bytes, total = size)\n" +
			"                }\n" +
			"                val result = HostApi.Download.savedResult(track = task.track.copy(lyrics = null), target = target, saved = saved, lyrics = lyrics)\n" +
			"                warnings.addAll(result.warnings)\n" +
			"                result.song?.let { song ->\n" +
			"                    hostAttempt({ songs.upsert(song) }) { _ -> warnings += result.failure }\n" +
			"                }\n" +
			"                transitions.taskComplete(task.id, location = saved.location, warnings = warnings, total = total, skipped = saved.skippedExisting)\n" +
			"            }\n" +
			"            scratch.delete()\n" +
			"            audio.delete()\n" +
			"        } catch (e: CancellationException) {\n" +
			"            withContext(NonCancellable) { transitions.taskCancel(task.id) }\n" +
			"            throw e\n" +
			"        } catch (e: Exception) {\n" +
			"            val phase = store.load().firstOrNull { it.id == task.id }?.status\n" +
			"            val causes = generateSequence<Throwable>(e) { it.cause }.take(64).map { cause ->\n" +
			"                DownloadCause(cause.javaClass.name, cause.message,\n" +
			"                    generateSequence<Class<*>>(cause.javaClass) { it.superclass }.map { it.name }.toList(),\n" +
			"                    if (errorLog == null) emptyList() else cause.stackTrace.map(StackTraceElement::toString))\n" +
			"            }.toList()\n" +
			"            val failure = HostApi.Download.failureReport(phase.toString(), e is UploadCommitTimeoutException, e::class.simpleName, causes)\n" +
			"            errorLog?.log(ErrorLogStore.Level.ERROR, \"Download\", failure.detail, e)\n" +
			"            transitions.taskError(task.id, message = failure.message)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun prepareAudio(task: DownloadTask, ref: OnlineTrackRef, scratch: File,\n" +
			"        warnings: MutableList<String>): Pair<File, String?> {\n" +
			"        val requested = LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT\n" +
			"        val (audioRef, extension) = downloadAudio(task.id, ref, requested, scratch)\n" +
			"        val audio = File(scratch.parentFile, downloadBaseName(task.track) + \".\" + extension)\n" +
			"        scratch.copyTo(audio, overwrite = true)\n" +
			"        transitions.taskMetadata(task.id)\n" +
			"        rate(task, audio, warnings)\n" +
			"        val (lyrics, cover) = collectMetadata(task, audioRef, warnings)\n" +
			"        val tags = HostApi.Download.prepareDownloadTags(track = task.track.copy(lyrics = null), lyrics = lyrics)\n" +
			"        val written = hostAttempt({ tagPort.writeTags(audio, tags, cover).ok }) { _ -> false }\n" +
			"        if (!written) scratch.copyTo(audio, overwrite = true)\n" +
			"        val cache = HostApi.Download.confirmCache(file = audio.absolutePath, written = written)\n" +
			"        cache.error?.let { error(it) }\n" +
			"        cache.warning?.let(warnings::add)\n" +
			"        val embedded = lyrics.takeIf { written }\n" +
			"        transitions.taskCached(task.id, audio.absolutePath, requireNotNull(cache.hash), warnings, embedded)\n" +
			"        scratch.delete()\n" +
			"        return audio to embedded\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun rate(task: DownloadTask, audio: File, warnings: MutableList<String>) {\n" +
			"        val report = downloadQualityReport(LxQuality.fromKey(task.quality) ?: LxQuality.DEFAULT,\n" +
			"            audio.extension, readAudioQuality(audio))\n" +
			"        report.warning?.let(warnings::add)\n" +
			"        transitions.taskRated(task.id, report = report, warnings = warnings)\n" +
			"    }\n" +
			"\n" +
			"    private val resolution by lazy { HostApi.Source.resolutionPolicy() }\n" +
			"\n" +
			"    private suspend fun resolveDownloadAudio(taskId: String, ref: OnlineTrackRef, quality: LxQuality,\n" +
			"        rejected: Set<String>): com.muses.player.core.lxsdk.LxMusicUrl {\n" +
			"        resolveAudio?.let { return it(ref, quality) }\n" +
			"        val expected = store.load().firstOrNull { it.id == taskId }?.track?.durationMs?.takeIf { it > 0 }\n" +
			"            ?: ref.expectedDurationMs()\n" +
			"        return lx.resolveMusicUrlInfo(ref.platform, ref.musicInfoJson, quality, downloadFallback = true,\n" +
			"            acceptUrl = { url -> url !in rejected && (urlProbe == null ||\n" +
			"                withTimeoutOrNull(resolution.probe) { urlProbe.canOpen(url, expected) } == true) },\n" +
			"            exactQuality = candidateProvider != null)\n" +
			"    }\n" +
			"\n" +
			"    /** 各平台的同档位资源全部不可用后才降档，歌词与封面使用最终下载的曲目引用。 */\n" +
			"    private suspend fun alternatives(ref: OnlineTrackRef): List<OnlineTrackRef> {\n" +
			"        val provider = candidateProvider ?: return emptyList()\n" +
			"        val platforms = lx.musicPlatforms()\n" +
			"        val items = hostOptional { withTimeoutOrNull(resolution.alternatives) { provider.candidates(ref, platforms) } }\n" +
			"            ?: return emptyList()\n" +
			"        return HostApi.Download.routingAlternatives(ref, platforms, items).map(items::get)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun downloadAudio(\n" +
			"        taskId: String, ref: OnlineTrackRef, requested: LxQuality, scratch: File,\n" +
			"    ): Pair<OnlineTrackRef, String> {\n" +
			"        var state = HostApi.Download.attemptStart(state = null, requested = requested.key, multi = candidateProvider != null)\n" +
			"        val items = mutableListOf(ref)\n" +
			"        val fallback = File(scratch.parentFile, \"audio.fallback\")\n" +
			"        val rejected = mutableSetOf<String>()\n" +
			"        var lastError: Exception? = null\n" +
			"        var truncated: DownloadQualityUnavailable? = null\n" +
			"        try {\n" +
			"            while (true) {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                when (state.Next) {\n" +
			"                    \"alternatives\" -> {\n" +
			"                        items.addAll(alternatives(ref))\n" +
			"                        state = HostApi.Download.attemptAlternatives(state = state, count = items.size - 1)\n" +
			"                        continue\n" +
			"                    }\n" +
			"                    \"restore\" -> {\n" +
			"                        fallback.copyTo(scratch, overwrite = true)\n" +
			"                        transitions.taskRestore(taskId, quality = state.BackupLevel, bytes = scratch.length())\n" +
			"                        return items[state.BackupIndex] to state.BackupExt\n" +
			"                    }\n" +
			"                    \"throw\" -> throw (if (state.PreferTruncated) truncated else null) ?: lastError\n" +
			"                        ?: IllegalStateException(state.Reason)\n" +
			"                    \"resolve\" -> Unit\n" +
			"                    else -> HostNotice.DownloadStep.fail()\n" +
			"                }\n" +
			"                val item = items[state.Index]\n" +
			"                val level = state.Level\n" +
			"                val quality = requireNotNull(LxQuality.fromKey(state.Levels[level]))\n" +
			"                var url: com.muses.player.core.lxsdk.LxMusicUrl? = null\n" +
			"                try {\n" +
			"                    val resolved = withTimeout(resolveTimeoutMs) { resolveDownloadAudio(taskId, item, quality, rejected) }\n" +
			"                    url = resolved\n" +
			"                    state = HostApi.Download.attemptUrl(state, resolved.quality?.key, resolved.url)\n" +
			"                    if (state.Next != \"fetch\") continue\n" +
			"                    if (state.Reset) {\n" +
			"                        scratch.delete()\n" +
			"                        transitions.taskReset(taskId)\n" +
			"                    }\n" +
			"                    transitions.taskDownloading(taskId, quality = resolved.quality?.key)\n" +
			"                    val ext = fetchAudio(taskId, resolved, scratch)\n" +
			"                    val actual = if (!state.Multi) null else {\n" +
			"                        val probe = File(scratch.parentFile, \"quality-probe.$ext\")\n" +
			"                        try {\n" +
			"                            scratch.copyTo(probe, overwrite = true)\n" +
			"                            readAudioQuality(probe)\n" +
			"                        } finally { probe.delete() }\n" +
			"                    }\n" +
			"                    state = HostApi.Download.attemptAudio(state, quality.name, actual, ext)\n" +
			"                    if (state.Next == \"accept\") return item to ext\n" +
			"                    if (state.Save) scratch.copyTo(fallback, overwrite = true)\n" +
			"                } catch (e: TimeoutCancellationException) {\n" +
			"                    currentCoroutineContext().ensureActive()\n" +
			"                    lastError = IllegalStateException(HostNotice.SourceSlow.text)\n" +
			"                    state = HostApi.Download.attemptTimeout(state)\n" +
			"                } catch (e: CancellationException) { throw e }\n" +
			"                catch (e: com.muses.player.core.lxsdk.LxResolveException) {\n" +
			"                    state = HostApi.Download.attemptResolveerror(state, rejected.isNotEmpty())\n" +
			"                    if (!state.KeepError) lastError = e\n" +
			"                } catch (e: DownloadQualityUnavailable) {\n" +
			"                    lastError = e\n" +
			"                    if (e.truncated) {\n" +
			"                        truncated = e\n" +
			"                        url?.let { rejected.add(it.url) }\n" +
			"                    }\n" +
			"                    state = HostApi.Download.attemptUnavailable(\n" +
			"                        state = state,\n" +
			"                        truncated = e.truncated,\n" +
			"                        retry = resolveAudio == null,\n" +
			"                        actual = url?.quality?.key,\n" +
			"                    )\n" +
			"                }\n" +
			"            }\n" +
			"        } finally { if (candidateProvider != null) fallback.delete() }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun fetchAudio(taskId: String, resolved: com.muses.player.core.lxsdk.LxMusicUrl, scratch: File): String {\n" +
			"        val current = store.load().firstOrNull { it.id == taskId }\n" +
			"        val validator = HostApi.Download.resumeToken(quality = resolved.quality?.key, requested = current?.requestedQuality, validator = current?.resumeValidator)\n" +
			"        val extension = runTransfer(taskId, resolved.url, validator = validator).Extension\n" +
			"        if (extension.isEmpty()) throw DownloadQualityUnavailable(HostNotice.AudioUnsupported.text)\n" +
			"        if (current != null) {\n" +
			"            val probe = File(scratch.parentFile, \"duration-probe.$extension\")\n" +
			"            try {\n" +
			"                scratch.copyTo(probe, overwrite = true)\n" +
			"                validateAudioDuration(probe, current.track)\n" +
			"            } catch (e: DownloadQualityUnavailable) {\n" +
			"                // 试听分片不能续传、不能作为音质降档的备用音频保存。\n" +
			"                scratch.delete()\n" +
			"                transitions.taskReset(taskId)\n" +
			"                throw e\n" +
			"            } finally { probe.delete() }\n" +
			"        }\n" +
			"        return extension\n" +
			"    }\n" +
			"\n" +
			"    private fun validateAudioDuration(audio: File, track: DownloadTrack) {\n" +
			"        val expected = track.durationMs.takeIf { it > 0 }\n" +
			"            ?: parseOnlineTrack(track.reference)?.expectedDurationMs()\n" +
			"        if (expected == null || expected < 90_000) return\n" +
			"        HostApi.Download.durationFailure(actual = audioDurationMs(audio), expected = expected)?.let {\n" +
			"            throw DownloadQualityUnavailable(it, truncated = true)\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun collectMetadata(task: DownloadTask, ref: OnlineTrackRef, warnings: MutableList<String>): Pair<String?, ByteArray?> {\n" +
			"        val seed = HostApi.Download.downloadMetaSeed(track = task.track, ref = ref)\n" +
			"        var lyrics = seed.lyrics\n" +
			"        val policy = HostApi.Download.metadataPolicy()\n" +
			"        var failed = false\n" +
			"        hostAttempt({\n" +
			"            val raw = withTimeoutOrNull(policy.script) { metadata.resolveLyrics(ref) }\n" +
			"            val script = raw?.let { LxLyricParser.parse(it.lyric, it.tlyric, it.rlyric, it.lxlyric) }\n" +
			"            val doc = if (script?.lines?.any { it.syllables.isNotEmpty() } == true) script else\n" +
			"                withTimeoutOrNull(policy.match) { lyricsMatcher?.matchDocument(task.track.id, task.track.title,\n" +
			"                    task.track.artist, task.track.album, task.track.durationMs, songPath = ref.encode()) } ?: script\n" +
			"            if (doc != null) lyrics = HostApi.Download.downloadMetaLyrics(\n" +
			"                lines = doc.lines.map { it.copy(syllables = emptyList()) },\n" +
			"            )\n" +
			"        }) { _ -> failed = true }\n" +
			"        val resolved = hostOptional { withTimeoutOrNull(policy.cover) { metadata.resolveCover(ref) } }\n" +
			"        val art = HostApi.Download.metadataArt(original = seed.cover, resolved = resolved)\n" +
			"        val cover = hostOptional {\n" +
			"            art.url?.let { url ->\n" +
			"                if (art.local) File(java.net.URI(url)).inputStream().use { it.readCoverBytes(policy.limit) }\n" +
			"                else network(Request.Builder().url(url.toHttpUrl()).build()) { response ->\n" +
			"                    check(response.isSuccessful)\n" +
			"                    response.body?.byteStream()?.use { it.readCoverBytes(policy.limit) }\n" +
			"                }\n" +
			"            }\n" +
			"        }\n" +
			"        warnings.addAll(HostApi.Download.metadataWarnings(failed = failed, lyrics = lyrics, cover = cover != null))\n" +
			"        return lyrics to cover\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun upload(files: List<File>, target: DownloadTarget, taskId: String, recoverUpload: Boolean): SavedDownload {\n" +
			"        val server = target.sourceId?.let { sources.getSource(it) }\n" +
			"        val plan = HostApi.Download.downloadUpload(server = server, path = target.directory)\n" +
			"        plan.error?.let { error(it) }\n" +
			"        val directory = requireNotNull(plan.directory)\n" +
			"        val source = requireNotNull(server)\n" +
			"        val authorization = Credentials.basic(source.username.orEmpty(),\n" +
			"            credentials.getPassword(source.id) ?: HostNotice.WebdavCredentials.fail())\n" +
			"        val audio = files.single()\n" +
			"        val upload = UploadParams(authorization, audio.name, recoverUpload, uploadConfirmDelayMs, uploadCommitTimeoutMs)\n" +
			"        val state = runTransfer(taskId, directory, upload = upload, audio = audio)\n" +
			"        return SavedDownload(state.Location, warnings = state.Warnings, skippedExisting = state.Skipped)\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun runTransfer(\n" +
			"        taskId: String, url: String, validator: String? = null,\n" +
			"        upload: UploadParams? = null, audio: File? = null,\n" +
			"    ): TransferState {\n" +
			"        val session = UUID.randomUUID().toString()\n" +
			"        var state: TransferState? = null\n" +
			"        suspend fun exchange(action: String) = when (action) {\n" +
			"            \"start\" -> NativeApi.transferStart(send = transfer, id = session, task = taskId, directory = storage.stagingDirectory.absolutePath,\n" +
			"                url = url, validator = validator, upload = upload)\n" +
			"            \"quality\" -> {\n" +
			"                val name = requireNotNull(state?.Probe)\n" +
			"                require(File(name).name == name && name.startsWith(\"quality-\"))\n" +
			"                val incoming = readAudioQuality(requireNotNull(audio))\n" +
			"                val old = readAudioQuality(File(audio.parentFile, name))\n" +
			"                NativeApi.transferQuality(send = transfer, id = session, validator = name, higher = incoming != null && old != null && incoming.higherThan(old))\n" +
			"            }\n" +
			"            \"cancel\" -> NativeApi.transferCancel(send = transfer, id = session)\n" +
			"            \"poll\" -> NativeApi.transferPoll(send = transfer, id = session)\n" +
			"            else -> HostNotice.TransferState.fail()\n" +
			"        }\n" +
			"        try {\n" +
			"            while (true) {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                val previous = state\n" +
			"                val update = exchange(previous?.Next ?: \"start\")\n" +
			"                state = update\n" +
			"                val plan = HostApi.Download.transferDecision(row = update, upload = upload != null, previous = previous?.Message)\n" +
			"                if (upload == null && plan.progress) transitions.taskProgress(taskId, update.Bytes, update.Total, update.Validator)\n" +
			"                if (upload != null && (plan.progress || plan.notice)) hostAttempt({\n" +
			"                    transitions.taskUpload(taskId, update.Bytes.takeIf { plan.progress }, update.Message.takeIf { plan.notice })\n" +
			"                }) { _ -> }\n" +
			"                if (plan.unavailable) throw DownloadQualityUnavailable(update.Error)\n" +
			"                if (plan.expired) throw UploadCommitTimeoutException()\n" +
			"                plan.error?.let { error(it) }\n" +
			"                if (plan.done) return update\n" +
			"            }\n" +
			"        } finally {\n" +
			"            if (state?.Done != true) withContext(NonCancellable) { runCatching { exchange(\"cancel\") } }\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    private suspend fun <T> network(request: Request, httpClient: OkHttpClient = client, block: suspend (Response) -> T): T = coroutineScope {\n" +
			"        val call = httpClient.newCall(request)\n" +
			"        val watcher = launch(Dispatchers.Default, start = CoroutineStart.UNDISPATCHED) {\n" +
			"            try { awaitCancellation() } finally { call.cancel() }\n" +
			"        }\n" +
			"        try { withContext(Dispatchers.IO) { call.execute().use { block(it) } } }\n" +
			"        catch (e: java.io.IOException) {\n" +
			"            // call.cancel() 导致的断连保留协程取消语义，避免完成核验后误走失败恢复。\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            throw e\n" +
			"        }\n" +
			"        finally { watcher.cancel() }\n" +
			"    }\n" +
			"}\n" +
			"\n" +
			"private class UploadCommitTimeoutException : IllegalStateException(\n" +
			"    HostNotice.UploadTimeout.text,\n" +
			")\n" +
			"\n" +
			"private class DownloadQualityUnavailable(message: String, val truncated: Boolean = false) : Exception(message)\n" +
			"\n" +
			"/** 展示根因而不是「下载失败」四个字：音源拒绝、格式不支持等都要能直接看到。 */\n" +
			"internal fun downloadFailureMessage(e: Exception): String = HostApi.Download.routingFailure(\n" +
			"    type = e::class.simpleName,\n" +
			"    messages = generateSequence(e as Throwable) { it.cause }.mapNotNull { it.message }.toList(),\n" +
			")\n",
		"MyGoDownloads": "package com.muses.player.download\n" +
			"\n" +
			"import com.muses.player.core.scrape.HostNotice\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import com.muses.player.core.model.Song\n" +
			"import com.muses.player.core.model.download.DownloadTarget\n" +
			"import java.io.File\n" +
			"import kotlinx.serialization.json.JsonObject\n" +
			"import kotlinx.serialization.json.buildJsonObject\n" +
			"import kotlinx.serialization.json.put\n" +
			"\n" +
			"class MyGoDownloads(\n" +
			"    private val manager: DownloadManager,\n" +
			"    private val settings: SettingsRepository,\n" +
			") {\n" +
			"    suspend fun enqueue(song: Song): JsonObject {\n" +
			"        val message = manager.enqueueSong(song)\n" +
			"        return buildJsonObject { put(\"message\", message) }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun preferences(\n" +
			"        action: String? = null,\n" +
			"        value: String = \"\",\n" +
			"        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },\n" +
			"    ): JsonObject {\n" +
			"        val problem = HostApi.Library.queueDownloadPreference(\n" +
			"            setting = action,\n" +
			"            value = value,\n" +
			"            absolute = action == \"directory\" && File(value).isAbsolute,\n" +
			"        )\n" +
			"        require(problem.isEmpty()) { problem }\n" +
			"        when (action) {\n" +
			"            \"quality\" -> settings.setDownloadPreferredQuality(value)\n" +
			"            \"directory\" -> settings.setDownloadDeviceDirectory(value)\n" +
			"            \"target\" -> {\n" +
			"                val target = resolveTarget(value)\n" +
			"                if (authorizeTarget(target)) manager.saveDefaultTarget(target)\n" +
			"            }\n" +
			"        }\n" +
			"        return buildJsonObject { }\n" +
			"    }\n" +
			"\n" +
			"    // 授权前用当前音源校验完整路径，不能信任客户端传来的目录。\n" +
			"    private suspend fun resolveTarget(key: String): DownloadTarget {\n" +
			"        val sources = manager.currentSources()\n" +
			"        return HostApi.Download.destinationTarget(key = key, sources = sources) ?: HostNotice.TargetChanged.fail()\n" +
			"    }\n" +
			"\n" +
			"    fun pendingDuplicate(): JsonObject {\n" +
			"        val prompt = manager.libraryDuplicatePrompt.value ?: return buildJsonObject { }\n" +
			"        return HostApi.Library.queueDuplicate(\n" +
			"            id = prompt.id,\n" +
			"            title = prompt.song.title,\n" +
			"            quality = prompt.quality,\n" +
			"            existing = prompt.existing.map { it.id },\n" +
			"        )\n" +
			"    }\n" +
			"\n" +
			"    suspend fun snapshot(): JsonObject {\n" +
			"        manager.awaitReady()\n" +
			"        return HostApi.Download.downloadView(scheduled = manager.scheduledTaskIds(), retrying = manager.scheduledScrapeUploadIds(),\n" +
			"            active = manager.uploadingScrapeId.value, uploads = manager.pendingScrapeUploads.value.map {\n" +
			"                com.muses.player.core.scrape.UploadSummary(it.id, it.title, it.error, it.sourceId)\n" +
			"            })\n" +
			"    }\n" +
			"\n" +
			"    suspend fun act(\n" +
			"        action: String,\n" +
			"        id: String?,\n" +
			"        value: String = \"\",\n" +
			"        authorizeTarget: suspend (DownloadTarget) -> Boolean = { true },\n" +
			"    ): JsonObject {\n" +
			"        val plan = HostApi.Download.downloadAction(operation = action, id = id, value = value)\n" +
			"        plan.error?.let { error(it) }\n" +
			"        when (plan.operation) {\n" +
			"            \"duplicate\" -> return pendingDuplicate()\n" +
			"            \"favoriteBatch\" -> {\n" +
			"                val started = manager.startFavorites(requireNotNull(plan.favorites))\n" +
			"                return buildJsonObject { put(\"started\", started) }\n" +
			"            }\n" +
			"            \"configure\" -> {\n" +
			"                val target = plan.target?.let { resolveTarget(it) }\n" +
			"                if (target == null || authorizeTarget(target)) {\n" +
			"                    check(manager.configureTask(plan.id, target, plan.quality)) { plan.failure }\n" +
			"                }\n" +
			"            }\n" +
			"            else -> plan.execute(manager, id)\n" +
			"        }\n" +
			"        return buildJsonObject { }\n" +
			"    }\n" +
			"\n" +
			"}\n",
		"DownloadStorage": "package com.muses.player.download\n" +
			"import com.muses.player.core.scrape.HostApi\n" +
			"\n" +
			"import kotlinx.serialization.json.*\n" +
			"\n" +
			"import com.muses.player.core.model.download.DownloadTarget\n" +
			"import com.muses.player.core.model.download.DownloadTask\n" +
			"import com.muses.player.core.data.repository.SettingsRepository\n" +
			"import java.io.File\n" +
			"import kotlinx.coroutines.ensureActive\n" +
			"import kotlinx.coroutines.currentCoroutineContext\n" +
			"\n" +
			"/** 下载先在私有目录完整写入标签，再提交到目标；目标端禁止覆盖已有文件。 */\n" +
			"interface DownloadStorage {\n" +
			"    val cacheDirectory: File\n" +
			"    val stagingDirectory: File get() = cacheDirectory\n" +
			"    suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload\n" +
			"\n" +
			"    /**\n" +
			"     * 已完成任务的目标文件是否还在（本地/设备下载）。\n" +
			"     * 判定不了时返回 true —— 宁可提示「已下载过」，也不要重复下一份文件。\n" +
			"     * WebDAV 是远端地址，判断在 [DownloadManager] 里做。\n" +
			"     */\n" +
			"    suspend fun exists(task: DownloadTask): Boolean\n" +
			"}\n" +
			"\n" +
			"expect fun createDownloadStorage(settings: SettingsRepository): DownloadStorage\n" +
			"\n" +
			"expect fun keepDownloadsRunning(running: Boolean)\n" +
			"\n" +
			"internal class DownloadCopy(private val files: List<File>, target: DownloadTarget, configured: String, default: File,\n" +
			"    private val progress: suspend (Long, Long) -> Unit) {\n" +
			"    val plan = HostApi.Storage.storagePlanSave(\n" +
			"        directory = target.directory,\n" +
			"        kind = target.kind.name,\n" +
			"        configured = configured,\n" +
			"        default = default.absolutePath,\n" +
			"        extensions = files.map { it.extension },\n" +
			"    )\n" +
			"    private val total = files.sumOf { it.length() }\n" +
			"    private val buffer = ByteArray(plan.buffer)\n" +
			"    private var copied = 0L\n" +
			"    private var lastProgress = 0L\n" +
			"\n" +
			"    suspend fun save(write: suspend (File, String) -> String): SavedDownload {\n" +
			"        var step = HostApi.Storage.copyStep(plan, -1, false)\n" +
			"        val warnings = mutableListOf<String>()\n" +
			"        var location: String? = null\n" +
			"        while (!step.done) {\n" +
			"            check(!step.fatal)\n" +
			"            currentCoroutineContext().ensureActive()\n" +
			"            val result = runCatching { write(files[step.index], step.mime) }\n" +
			"            val failure = result.exceptionOrNull()\n" +
			"            if (failure != null && failure !is Exception || failure is kotlinx.coroutines.CancellationException) throw requireNotNull(failure)\n" +
			"            if (step.index == 0) location = result.getOrNull()\n" +
			"            step = HostApi.Storage.copyStep(plan, step.index, failure != null)\n" +
			"            if (step.fatal) throw requireNotNull(failure)\n" +
			"            step.warning?.let(warnings::add)\n" +
			"        }\n" +
			"        progress(copied, total)\n" +
			"        return SavedDownload(requireNotNull(location), File(plan.root, files.first().name).absolutePath, warnings)\n" +
			"    }\n" +
			"\n" +
			"    suspend fun advance(bytes: Long) {\n" +
			"        copied += bytes\n" +
			"        val now = System.nanoTime()\n" +
			"        if (now - lastProgress > plan.interval) {\n" +
			"            progress(copied, total)\n" +
			"            lastProgress = now\n" +
			"        }\n" +
			"    }\n" +
			"\n" +
			"    suspend fun copy(file: File, output: java.io.OutputStream) {\n" +
			"        file.inputStream().use { input ->\n" +
			"            while (true) {\n" +
			"                currentCoroutineContext().ensureActive()\n" +
			"                val count = input.read(buffer)\n" +
			"                if (count < 0) break\n" +
			"                output.write(buffer, 0, count)\n" +
			"                advance(count.toLong())\n" +
			"            }\n" +
			"        }\n" +
			"    }\n" +
			"}\n",
	},
}
