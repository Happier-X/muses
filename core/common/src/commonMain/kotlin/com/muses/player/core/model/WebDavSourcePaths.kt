package com.muses.player.core.model
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

fun decodeWebDavSourcePaths(path: String?): List<String> = HostApi.destinationPaths(path = path)

fun buildWebDavUrl(serverUrl: String, path: String): String = HostApi.destinationUrl(server = serverUrl, path = path)
