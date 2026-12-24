package com.muses.player.core.model
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import kotlinx.serialization.json.*

fun decodeWebDavSourcePaths(path: String?): List<String> = hostResult(HostApi.destinationPaths(path = path))

fun buildWebDavUrl(serverUrl: String, path: String): String = hostResult(HostApi.destinationUrl(server = serverUrl, path = path))
