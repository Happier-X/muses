package dev.mygo

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.result.contract.ActivityResultContract
import androidx.activity.result.contract.ActivityResultContracts
import com.muses.player.core.data.repository.ScanMergeResult
import com.muses.player.feature.sources.LibraryRefreshScanner
import com.muses.player.feature.sources.resolveLocalFolderPath
import java.util.UUID
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

private val permissionRequests = Mutex()

internal data class LocalScanOutcome(val message: String, val result: ScanMergeResult? = null)

internal suspend fun scanLocalMusic(
    host: MyGoActivity,
    scanner: LibraryRefreshScanner,
    pickFolder: Boolean,
    sourceId: String? = null,
): LocalScanOutcome {
    check(host.requestLocalMusicPermission()) { "需要音乐和音频访问权限才能扫描本地曲库" }
    if (!pickFolder) {
        if (sourceId != null) {
            val (message, result) = scanner.scanLocalFolderResult(sourceId)
            return LocalScanOutcome(message, result)
        }
        return LocalScanOutcome(scanner.refreshLocal())
    }

    val path = host.pickLocalMusicDirectory() ?: return LocalScanOutcome("")
    return LocalScanOutcome(scanner.importLocalFolder(path))
}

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
