package com.muses.player.core.scrape.writeback
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

/**
 * 刮削写回失败文案映射（规格书 = src/features/scrape/failure-copy.ts，逐条翻译）。
 *
 * code → 人话文案与原因分组，供刮削结果态展示/汇总归类；
 * 未知 code 兜底显示原始 message，保证新增错误码不被吞掉。
 */

/** 失败原因分组：网络 / 认证（凭据、配置）/ 上传 / 其他 */
enum class WritebackFailureCategory {
    NETWORK,
    AUTH,
    UPLOAD,
    OTHER,
}

/** describeWritebackFailure 的入参形态 */
data class WritebackFailureInput(
    val fileResultCode: String?,
    val fileResultMessage: String?,
    val error: String? = null,
)

fun classifyWritebackFailure(code: String?): WritebackFailureCategory =
    hostResult(HostApi.recordsCategory(code = code))

fun describeWritebackFailure(input: WritebackFailureInput): String = hostResult(HostApi.recordsFailure(
    code = input.fileResultCode,
    message = input.fileResultMessage,
    problem = input.error,
))
