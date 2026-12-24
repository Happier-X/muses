package dev.mygo

import com.muses.player.core.scrape.HostNotice

import android.content.Intent
import android.content.pm.PackageManager
import androidx.activity.result.contract.ActivityResultContract
import androidx.activity.result.contract.ActivityResultContracts
import android.net.Uri
import android.os.Environment
import android.provider.DocumentsContract
import java.util.UUID
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

private val permissionRequests = Mutex()

internal suspend fun MyGoActivity.requestStartupPermissions() = permissionRequests.withLock {
    val missing = MusicPermissions.startup
        .filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
    if (missing.isNotEmpty()) {
        awaitResult(ActivityResultContracts.RequestMultiplePermissions(), missing.toTypedArray())
    }
}

internal suspend fun MyGoActivity.requestLocalMusicPermission(): Boolean = permissionRequests.withLock {
    val permission = MusicPermissions.library
    checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED ||
        awaitResult(ActivityResultContracts.RequestPermission(), permission)
}

internal suspend fun MyGoActivity.pickLocalMusicDirectory(): String? {
    val uri = awaitResult(ActivityResultContracts.OpenDocumentTree(), null) ?: return null
    val path = requireNotNull(resolveLocalFolderPath(uri)) { HostNotice.SelectStorage.text }
    contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
    return path
}

internal suspend fun <I, O> MyGoActivity.awaitResult(contract: ActivityResultContract<I, O>, input: I): O {
    val result = CompletableDeferred<O>()
    val launcher = activityResultRegistry.register("muses-picker-${UUID.randomUUID()}", contract) {
        result.complete(it)
    }
    try {
        launcher.launch(input)
        return result.await()
    } finally {
        launcher.unregister()
    }
}

/** DocumentsContract 文档 id 转物理路径（externalstorage provider 标准格式）。 */
internal fun resolveLocalFolderPath(treeUri: Uri): String? =
    runCatching {
        com.muses.player.core.scrape.HostApi.Storage.localFolder(
            treeUri.authority,
            DocumentsContract.getTreeDocumentId(treeUri),
            Environment.getExternalStorageDirectory().absolutePath,
        )
    }.getOrNull()

internal fun MyGoActivity.requireMusicPermission(path: String) {
    require(contentResolver.persistedUriPermissions.any {
        it.isReadPermission && resolveLocalFolderPath(it.uri)?.trimEnd('/') == path.trimEnd('/')
    }) { HostNotice.MusicPermission.text }
}
