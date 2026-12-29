package dev.mygo

import com.muses.player.core.model.download.DownloadStatus
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Test

class DownloadStatusTest {
    @Test fun displayPropertiesDoNotChangeStoredQueue() {
        val serializer = DownloadStatus.serializer()
        for (status in DownloadStatus.entries) {
            val stored = "\"${status.name}\""
            assertEquals(stored, Json.encodeToString(serializer, status))
            assertEquals(status, Json.decodeFromString(serializer, stored))
        }
        assertEquals("准备下载", DownloadStatus.PREPARING.label)
        assertEquals("下载中", DownloadStatus.DOWNLOADING.label)
    }
}
