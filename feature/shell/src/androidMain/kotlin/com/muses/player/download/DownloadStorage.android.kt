package com.muses.player.download

import com.muses.player.core.scrape.HostNotice

import android.content.ContentValues
import android.content.Context
import android.media.MediaScannerConnection
import android.net.Uri
import android.os.Environment
import android.provider.DocumentsContract
import android.provider.MediaStore
import com.muses.player.core.model.download.DownloadTarget
import com.muses.player.core.model.download.DownloadTask
import com.muses.player.core.data.repository.SettingsRepository
import java.io.File
import kotlinx.coroutines.flow.first
import org.koin.core.context.GlobalContext

actual fun createDownloadStorage(settings: SettingsRepository): DownloadStorage =
    AndroidDownloadStorage(GlobalContext.get().get(), settings)

private class AndroidDownloadStorage(
    private val context: Context,
    private val settings: SettingsRepository,
) : DownloadStorage {
    override val cacheDirectory = File(context.cacheDir, "downloads")
    override val stagingDirectory = File(context.filesDir, "pending-downloads")
    private val resolver get() = context.contentResolver

    override suspend fun exists(task: DownloadTask): Boolean {
        val location = task.savedLocation ?: return false
        // 设备/本地下载落的是 SAF 或 MediaStore 的 content URI，按 URI 查存在性
        if (location.startsWith("content://")) {
            return runCatching {
                resolver.query(Uri.parse(location), arrayOf(MediaStore.MediaColumns._ID), null, null, null)
                    ?.use { cursor -> cursor.moveToFirst() }
                    ?: false
            }.getOrDefault(true)
        }
        return runCatching { File(location).isFile }.getOrDefault(true)
    }

    override suspend fun save(files: List<File>, target: DownloadTarget, progress: suspend (Long, Long) -> Unit): SavedDownload {
        val copy = DownloadCopy(files, target, settings.downloadDeviceDirectory.first(),
            File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), "Muses"), progress)
        val warnings = mutableListOf<String>()
        val physicalDirectory = File(copy.plan.root)
        val parent = if (copy.plan.grant) findAuthorizedDirectory(physicalDirectory) else null
        var audioUri: Uri? = null
        for ((index, file) in files.withIndex()) {
            var created: Uri? = null
            try {
            val mime = copy.plan.types[index]
            val uri = if (parent != null) {
                val tree = parent.first
                val children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, DocumentsContract.getDocumentId(parent.second))
                val exists = resolver.query(children, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)?.use { cursor ->
                    var found = false
                    while (cursor.moveToNext()) if (cursor.getString(0) == file.name) found = true
                    found
                } ?: HostNotice.FolderCheck.fail()
                check(!exists) { HostNotice.FileExists.text }
                DocumentsContract.createDocument(resolver, parent.second, mime, file.name) ?: HostNotice.CreateDocument.fail()
            } else {
                resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, ContentValues().apply {
                    put(MediaStore.MediaColumns.DISPLAY_NAME, file.name)
                    put(MediaStore.MediaColumns.MIME_TYPE, mime)
                    put(MediaStore.MediaColumns.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/Muses")
                    put(MediaStore.MediaColumns.IS_PENDING, 1)
                }) ?: HostNotice.CreateDownload.fail()
            }
            created = uri
            resolver.openOutputStream(uri, "w")?.use { copy.copy(file, it) } ?: HostNotice.WritePermission.fail()
            if (parent == null) resolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
            if (index == 0) audioUri = uri
            } catch (e: Exception) {
                // 只清理此次创建且未发布的半成品，不触碰原有文件。
                created?.let { uri -> runCatching {
                    if (parent != null) DocumentsContract.deleteDocument(resolver, uri) else resolver.delete(uri, null, null)
                } }
                if (index == 0 || e is kotlinx.coroutines.CancellationException) throw e
                warnings += copy.plan.warnings[index]
            }
        }
        val physical = File(physicalDirectory, files.first().name).absolutePath
        MediaScannerConnection.scanFile(context, arrayOf(physical), null, null)
        copy.finish()
        return SavedDownload(audioUri!!.toString(), physical, warnings)
    }

    private fun findAuthorizedDirectory(directory: File): Pair<Uri, Uri> {
        val grants = resolver.persistedUriPermissions
            .filter { it.isWritePermission && it.uri.authority == "com.android.externalstorage.documents" }
            .mapNotNull { p -> runCatching { p.uri to DocumentsContract.getTreeDocumentId(p.uri) }.getOrNull() }
        val grant = com.muses.player.core.scrape.writeback.storageGrant(directory.canonicalPath, grants.map { it.second },
            Environment.getExternalStorageDirectory().canonicalPath, false) ?: HostNotice.FolderGrant.fail()
        val permission = grants[grant.index]
        var current = DocumentsContract.buildDocumentUriUsingTree(permission.first, permission.second)
        for (part in grant.parts) {
            val children = DocumentsContract.buildChildDocumentsUriUsingTree(permission.first, DocumentsContract.getDocumentId(current))
            val found = resolver.query(children, arrayOf(DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME, DocumentsContract.Document.COLUMN_MIME_TYPE), null, null, null)?.use { cursor ->
                var id: String? = null
                while (cursor.moveToNext()) if (cursor.getString(1) == part && cursor.getString(2) == DocumentsContract.Document.MIME_TYPE_DIR) id = cursor.getString(0)
                id
            } ?: HostNotice.FolderMissing.fail()
            current = DocumentsContract.buildDocumentUriUsingTree(permission.first, found)
        }
        return permission.first to current
    }
}
