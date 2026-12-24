package com.muses.player.core.media.scanner
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.scrape.payload

import com.muses.player.core.data.db.SongTags
import com.muses.player.core.model.Song

/**
 * 播放时懒扫描编排（U26 上收自安卓 PlaybackService.onEvents，android/desktop 双端共用）。
 *
 * 契约（与安卓侧逐字对齐）：
 * - 调用方核对缓存有效性后提供文件快照，版本已齐也允许更新；
 * - 数据库只缓存文件实际标签，旧刮削标记不能阻挡刷新；
 * - 空字段表示文件中没有该标签，读取失败则传 null 并保留数据库；
 * - 入库走 SongRepository.upsert 唯一路径（同步重建派生索引）。
 *
 * @param tags 文件标签快照（调用方负责读取：安卓经 AudioTagReader Range 探测，
 *   桌面经 JaudiotaggerTagPort 读本地缓存文件）；null = 读取失败，本次跳过（下次重试）。
 * @return 更新后的 Song（需入库），或 null（快照未变化 / 标签读取失败）。
 */
object PlaybackLazyScan {

    fun merge(song: Song, tags: com.muses.player.core.scrape.PlaybackTags?): Song? =
        HostApi.Media.playbackTags(SongTags.TAGS_VERSION, song, tags)
}
