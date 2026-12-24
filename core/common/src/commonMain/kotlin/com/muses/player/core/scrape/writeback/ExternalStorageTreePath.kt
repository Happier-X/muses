package com.muses.player.core.scrape.writeback

import com.muses.player.core.scrape.payload
import com.muses.player.core.scrape.workflow
import kotlinx.serialization.json.put

@kotlinx.serialization.Serializable
data class StorageGrant(val index: Int, val document: String, val parts: List<String>)

fun storageGrant(path: String, trees: List<String>, primaryRoot: String, file: Boolean): StorageGrant? =
    workflow("storagePlan") {
        put("cmd", "grant")
        put("path", path)
        put("trees", payload(trees))
        put("primary", primaryRoot)
        put("file", file)
    }

fun externalStorageDocumentId(path: String, treeId: String, primaryRoot: String): String? =
    storageGrant(path, listOf(treeId), primaryRoot, true)?.document

fun audioExtension(name: String?): String? = workflow("storagePlan") {
    put("cmd", "extension")
    put("name", name)
}

fun recoveryFailure(started: Boolean, restored: Boolean, backup: String, detail: String?): com.muses.player.core.model.scrape.FileWriteResult =
    workflow("storagePlan") {
        put("cmd", "recovery")
        put("started", started)
        put("restored", restored)
        put("backup", backup)
        put("detail", detail)
    }
