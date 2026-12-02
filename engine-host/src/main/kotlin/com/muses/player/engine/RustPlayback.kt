package com.muses.player.engine

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal class RustPlayback(port: Int, token: String) {
    private val executable = System.getProperty("muses.audio.executable")
        ?: "windows-nsh/audio-engine/target/release/muses-audio.exe"
    private val process = ProcessBuilder(
        File(executable).absolutePath,
        "http://127.0.0.1:$port/library/playback-source",
        token,
    ).redirectError(ProcessBuilder.Redirect.INHERIT).start()
    private val commands = process.outputStream.bufferedWriter(Charsets.UTF_8)
    private val replies = process.inputStream.bufferedReader(Charsets.UTF_8)

    @Synchronized
    fun request(action: String, fields: JsonObject): JsonObject {
        commands.write(buildJsonObject {
            put("action", action)
            fields.forEach { (key, value) -> put(key, value) }
        }.toString())
        commands.newLine()
        commands.flush()
        return Json.decodeFromString<JsonObject>(checkNotNull(replies.readLine()) { "Rust 播放进程已退出" })
    }

    fun close() {
        process.destroy()
    }
}
