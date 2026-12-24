package com.muses.player.core.model

import com.muses.player.core.scrape.workflow
import kotlinx.serialization.json.*


fun decodeWebDavSourcePaths(path: String?): List<String> = workflow("destination") {
    put("cmd", "paths")
    put("path", path)
}

fun buildWebDavUrl(serverUrl: String, path: String): String = workflow("destination") {
    put("cmd", "url")
    put("server", serverUrl)
    put("path", path)
}
