package com.muses.player.core.scrape.ports
import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.hostAttempt
import com.muses.player.core.scrape.HostApi
import kotlinx.serialization.json.*
import com.muses.player.core.model.scrape.FileWriteResult
import com.muses.player.core.model.scrape.ScrapeChanges
import java.io.File
import kotlinx.coroutines.CancellationException
import org.jaudiotagger.audio.AudioFileIO
import org.jaudiotagger.tag.FieldKey
import com.muses.player.core.media.scanner.qualityLabel
import org.jaudiotagger.tag.Tag

/** 安卓与桌面共用的标签读写实现。安卓封面写入绕开 javax.imageio。 */
object JaudiotaggerTagPort : TagPort {

    // ── TagPort：读 ───────────────────────────────────────

    /**
     * 通用读（AudioFileIO 全量解析，取文本字段 + 首帧封面 + 时长）；失败返回 null。
     *
     * 封面提取单独隔离：`firstArtwork` 会对特定文件抛异常（实测 jaudiotagger 3.0.1
     * `FlacTag.getArtworkList` 在无内嵌图时 NPE；损坏 APIC 帧同理）。封面失败只丢封面，不得拖累文本/歌词整体返回 null——
     * 否则调用方（懒扫描/刮削）会误判整曲无标签。
     */
    override fun readSnapshot(file: File): AudioFileSnapshot? {
        val tags = readTags(file) ?: return null
        return hostAttempt({
            val tag = AudioFileIO.read(file).tag
            val artwork = tag?.firstArtwork
            val bytes = artwork?.binaryData
            AudioFileSnapshot(tags.copy(cover = bytes), artwork == null || bytes?.isNotEmpty() == true)
        }) { _ -> AudioFileSnapshot(tags, false) }
    }

    override fun readTags(file: File): TagPortTags? {
        return try {
            val audioFile = AudioFileIO.read(file)
            val tag = audioFile.tag
            tag.snapshot(audioFile.audioHeader?.trackLength?.times(1000L) ?: 0L, audioFile.audioHeader.qualityLabel())
        } catch (e: CancellationException) {
            throw e
        } catch (_: Throwable) {
            // WebDAV 头部探测可能没有完整音频帧，直接解析完整的 ID3 标签。
            runCatching {
                if (file.length() > 4L * 1024 * 1024) return@runCatching null
                val bytes = file.readBytes()
                val version = HostApi.Write.tagPlanId3(
                    prefix = java.util.Base64.getEncoder().encodeToString(bytes.copyOf(minOf(10, bytes.size))),
                    length = bytes.size,
                ) ?: return@runCatching null
                val buffer = java.nio.ByteBuffer.wrap(bytes)
                val tag = when (version) {
                    4 -> org.jaudiotagger.tag.id3.ID3v24Tag(buffer)
                    3 -> org.jaudiotagger.tag.id3.ID3v23Tag(buffer)
                    else -> return@runCatching null
                }
                tag.snapshot()
            }.getOrNull()
        }
    }

    /** 封面单独隔离读取（首帧二进制；损坏/不支持的内嵌图返回 null，不抛） */
    fun readCoverSafely(tag: Tag?): ByteArray? =
        runCatching { tag?.firstArtwork?.binaryData }.getOrNull()

    // ── TagPort：写（文件 + ScrapeChanges → 结果）──────────

    /**
     * 写入刮削变更（对齐原 WritebackOrchestrator.buildTagRequest 映射，语义冻结）：
     * null = 不修改；`lyrics == ""` → clearLyrics；`coverUri == ""` → clearCover。
     */
    override fun writeTags(file: File, changes: ScrapeChanges, coverBytes: ByteArray?): FileWriteResult {
        // 在读取或修改音频前拒绝错误页、文本和无法识别的封面数据。
        val plan = HostApi.Write.tagHeader(
            changes = changes, prefix = coverBytes?.let { java.util.Base64.getEncoder().encodeToString(it.copyOf(minOf(it.size, 256 * 1024))) }
        )
        plan.error?.let { return it }
        return try {
            val audioFile = AudioFileIO.read(file)
            val tag = audioFile.tagOrCreateAndSetDefault
            for ((name, value) in plan.edits) {
                val key = FieldKey.valueOf(name)
                when {
                    value.isNotEmpty() -> tag.setField(key, value)
                    key == FieldKey.LYRICS -> runCatching { tag.deleteField(key) }
                    else -> tag.deleteField(key)
                }
            }
            if (plan.remove) runCatching { tag.deleteArtworkField() }
            if (plan.mime != null) tag.addField(AndroidSafeArtwork(plan, requireNotNull(coverBytes)))
            AudioFileIO.write(audioFile)
            FileWriteResult(ok = true)
        } catch (e: Throwable) {
            // 协程取消需原样重抛，不计为 write_failed
            if (e is CancellationException) throw e
            if (e is InterruptedException) throw e
            // 对齐 Web writeLocalAudioMetadata：异常折叠为 ok=false + code，不让上层崩溃
            FileWriteResult(
                ok = false,
                code = "write_failed",
                message = HostNotice.TagWrite.detail(e),
            )
        }
    }

}
