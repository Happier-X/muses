package com.muses.player.core.scrape.writeback
import com.muses.player.core.scrape.HostApi

import com.muses.player.core.scrape.payload

fun storageGrant(path: String, trees: List<String>, primaryRoot: String, file: Boolean): StorageGrant? =
    HostApi.Storage.storagePlanGrant(path = path, trees = payload(trees), primary = primaryRoot, file = file)

fun audioExtension(name: String?): String? = HostApi.Storage.storagePlanExtension(name = name)

fun recoveryFailure(started: Boolean, restored: Boolean, backup: String, detail: String?): com.muses.player.core.model.scrape.FileWriteResult =
    HostApi.Storage.storagePlanRecovery(
        started = started,
        restored = restored,
        backup = backup,
        detail = detail,
    )
