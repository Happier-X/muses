package dev.mygo

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.result.contract.ActivityResultContract
import androidx.activity.result.contract.ActivityResultContracts
import com.muses.player.feature.sources.LibraryRefreshScanner
import com.muses.player.feature.sources.resolveLocalFolderPath
import java.util.UUID
import kotlinx.coroutines.CompletableDeferred

internal suspend fun scanLocalMusic(
    host: MyGoActivity,
    scanner: LibraryRefreshScanner,
    pickFolder: Boolean,
    sourceId: String? = null,
): String {
    val permission = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        Manifest.permission.READ_MEDIA_AUDIO
    } else {
        Manifest.permission.READ_EXTERNAL_STORAGE
    }
    if (host.checkSelfPermission(permission) != PackageManager.PERMISSION_GRANTED) {
        val granted = host.awaitResult(ActivityResultContracts.RequestPermission(), permission)
        check(granted) { "需要音乐和音频访问权限才能扫描本地曲库" }
    }
    if (!pickFolder) return sourceId?.let { scanner.scanLocalFolder(it) } ?: scanner.refreshLocal()

    val uri = host.awaitResult(ActivityResultContracts.OpenDocumentTree(), null) ?: return ""
    val path = requireNotNull(resolveLocalFolderPath(uri)) { "请选择设备存储或存储卡中的音乐文件夹" }
    host.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
    return scanner.importLocalFolder(path)
}

private suspend fun <I, O> MyGoActivity.awaitResult(contract: ActivityResultContract<I, O>, input: I): O {
    val result = CompletableDeferred<O>()
    val launcher = activityResultRegistry.register("muses-local-music-${UUID.randomUUID()}", contract) {
        result.complete(it)
    }
    try {
        launcher.launch(input)
        return result.await()
    } finally {
        launcher.unregister()
    }
}
