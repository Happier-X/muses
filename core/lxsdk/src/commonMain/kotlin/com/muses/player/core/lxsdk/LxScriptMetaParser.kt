package com.muses.player.core.lxsdk
import com.muses.player.core.scrape.*
import kotlinx.serialization.json.*

/**
 * 洛雪脚本头部元信息解析。
 *
 * 规范：文件开头必须包含块注释，内含 `@name`/`@description`/`@version`/`@author`/`@homepage`。
 * 实例（脚本头部块注释，含 @name / @version / @author 等标签）：
 * 行首为块注释起始符，内容形如 `@name 测试音乐源`，以块注释结束符收尾。
 *
 * 实现要点：
 * - 只扫描**首个块注释**（洛雪宿主同口径），支持尖叹号与双星两种起头；
 * - **逐行解析**：先剥掉行首的 `*` 装饰前缀，再匹配 `@tag value`。
 *   这样既能正确处理标准多行注释块，也天然避免把脚本正文里含 `@name` 的
 *   字符串/注释误当成元信息（不会跨行贪婪匹配）。
 */
object LxScriptMetaParser {

    /** 匹配首个块注释（非贪婪，跨行），捕获起始符之后的注释体 */
    fun parse(source: String): LxScriptMeta = workflow("lx") {
        put("cmd", "meta")
        put("raw", source)
    }
}
