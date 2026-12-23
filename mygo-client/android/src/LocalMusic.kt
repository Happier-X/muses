package dev.mygo

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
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
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return@withLock
    val missing = listOf(Manifest.permission.READ_MEDIA_AUDIO, Manifest.permission.POST_NOTIFICATIONS)
        .filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
    if (missing.isNotEmpty()) {
        awaitResult(ActivityResultContracts.RequestMultiplePermissions(), missing.toTypedArray())
    }
}

internal suspend fun MyGoActivity.requestLocalMusicPermission(): Boolean = permissionRequests.withLock {
    val permission = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        Manifest.permission.READ_MEDIA_AUDIO
    } else {
        Manifest.permission.READ_EXTERNAL_STORAGE
    }
    checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED ||
        awaitResult(ActivityResultContracts.RequestPermission(), permission)
}

internal suspend fun MyGoActivity.pickLocalMusicDirectory(): String? {
    val uri = awaitResult(ActivityResultContracts.OpenDocumentTree(), null) ?: return null
    val path = requireNotNull(resolveLocalFolderPath(uri)) { "请选择设备存储或存储卡中的音乐文件夹" }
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
        require(treeUri.authority == "com.android.externalstorage.documents")
        val docId = DocumentsContract.getTreeDocumentId(treeUri)
        val (volume, subPath) = docId.split(':', limit = 2).let { it[0] to it.getOrElse(1) { "" } }
        require(volume.isNotBlank() && '/' !in volume && volume != "." && volume != "..")
        require(subPath.split('/').none { it == "." || it == ".." })
        when {
            volume.equals("primary", ignoreCase = true) ->
                Environment.getExternalStorageDirectory().absolutePath + if (subPath.isNotEmpty()) "/$subPath" else ""
            else -> "/storage/$volume" + if (subPath.isNotEmpty()) "/$subPath" else ""
        }
    }.getOrNull()

internal fun MyGoActivity.requireMusicPermission(path: String) {
    require(contentResolver.persistedUriPermissions.any {
        it.isReadPermission && resolveLocalFolderPath(it.uri)?.trimEnd('/') == path.trimEnd('/')
    }) { "请重新选择音乐文件夹并授予访问权限" }
}
