package com.muses.player.core.lyrics.fixture

import com.muses.player.core.lyrics.parser.GoLyrics

open class GoLyricFixture {
    init {
        GoLyrics.request = { data ->
            val host = ProcessBuilder(checkNotNull(System.getProperty("muses.test.lyrics")))
                .redirectError(ProcessBuilder.Redirect.INHERIT).start()
            try {
                host.outputStream.use { it.write(data) }
                val reply = host.inputStream.use { it.readBytes() }
                check(host.waitFor() == 0)
                reply
            } finally {
                host.destroy()
            }
        }
    }
}
