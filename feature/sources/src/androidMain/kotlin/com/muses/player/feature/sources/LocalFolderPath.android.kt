package com.muses.player.feature.sources

import android.net.Uri
import android.os.Environment
import android.provider.DocumentsContract

/** DocumentsContract 文档 id 转物理路径（externalstorage provider 标准格式）。 */
fun resolveLocalFolderPath(treeUri: Uri): String? =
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
