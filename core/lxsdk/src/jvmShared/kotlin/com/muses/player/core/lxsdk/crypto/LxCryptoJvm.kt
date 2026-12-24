package com.muses.player.core.lxsdk.crypto

import com.muses.player.core.scrape.workflow
import java.util.Base64
import kotlinx.serialization.json.put

/** 脚本宿主保留字节接口，编码、压缩和加密由 MyGo 执行。 */
open class LxCryptoJvm : LxCrypto {
    override val methods by lazy { workflow<List<String>>("lxRuntime") { put("cmd", "tools") } }

    override fun invoke(name: String, args: List<Any?>): String? {
        if (name in listOf("inflate", "deflate") && args.firstOrNull() !is String) return null
        return requireNotNull(workflow<String?>("lxRuntime") {
            put("cmd", "tool")
            put("method", name)
            put("size", (args.firstOrNull() as? Number)?.toInt())
            put("input", args.firstOrNull() as? String)
            put("second", args.getOrNull(1) as? String)
            put("third", args.getOrNull(2) as? String)
            put("fourth", args.getOrNull(3) as? String)
        }) { "脚本工具调用失败：$name" }
    }

    private fun call(cmd: String, data: ByteArray? = null, input: String? = null, format: String? = null,
        key: String? = null, iv: String? = null, size: Int? = null): String =
        requireNotNull(workflow<String?>("lxCodec") {
            put("cmd", cmd)
            data?.let { put("data", Base64.getEncoder().encodeToString(it)) }
            put("input", input)
            put("format", format)
            put("key", key)
            put("iv", iv)
            put("size", size)
        }) { "音源脚本字节转换失败，请检查参数和数据格式" }

    override fun md5(input: String) = call("md5", input = input)
    override fun randomBytes(size: Int) = call("random", size = size)
    override fun aesEncrypt(data: ByteArray, mode: String, key: String, iv: String?) =
        call("aes", data, format = mode, key = key, iv = iv)
    override fun rsaEncrypt(data: ByteArray, key: String) = call("rsa", data, key = key)
    override fun inflate(data: ByteArray): ByteArray = Base64.getDecoder().decode(call("inflate", data))
    override fun deflate(data: ByteArray): ByteArray = Base64.getDecoder().decode(call("deflate", data))
    override fun bufferFrom(data: String, encoding: String): ByteArray =
        Base64.getDecoder().decode(call("from", input = data, format = encoding))
    override fun bufferToString(data: ByteArray, format: String) = call("to", data, format = format)
}
