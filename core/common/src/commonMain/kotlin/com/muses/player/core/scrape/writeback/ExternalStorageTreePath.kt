package com.muses.player.core.scrape.writeback
import com.muses.player.core.scrape.HostApi
import com.muses.player.core.scrape.hostResult

import com.muses.player.core.scrape.payload
import kotlinx.serialization.json.put

@kotlinx.serialization.Serializable
data class StorageGrant(val index: Int, val document: String, val parts: List<String>)

fun storageGrant(path: String, trees: List<String>, primaryRoot: String, file: Boolean): StorageGrant? =
    hostResult(HostApi.storagePlanGrant(path = path, trees = payload(trees), primary = primaryRoot, file = file))

fun externalStorageDocumentId(path: String, treeId: String, primaryRoot: String): String? =
    storageGrant(path, listOf(treeId), primaryRoot, true)?.document

fun audioExtension(name: String?): String? = hostResult(HostApi.storagePlanExtension(name = name))

fun recoveryFailure(started: Boolean, restored: Boolean, backup: String, detail: String?): com.muses.player.core.model.scrape.FileWriteResult =
    hostResult(HostApi.storagePlanRecovery(
        started = started,
        restored = restored,
        backup = backup,
        detail = detail,
    ))
