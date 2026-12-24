package com.muses.player.core.lyrics.fixture

import com.muses.player.core.lyrics.parser.GoLyrics
import com.muses.player.core.scrape.GoMetadata

private object Host {
    private val host = ProcessBuilder(checkNotNull(System.getProperty("muses.test.lyrics")))
        .redirectError(ProcessBuilder.Redirect.INHERIT).start()
    private val responses = host.inputStream.bufferedReader(Charsets.UTF_8)

    @Synchronized
    fun exchange(data: ByteArray): ByteArray {
        host.outputStream.apply { write(data); write(10); flush() }
        return checkNotNull(responses.readLine()).encodeToByteArray()
    }
}

open class GoLyricFixture {
    init {
        GoLyrics.request = Host::exchange
        GoMetadata.request = Host::exchange
    }
}
