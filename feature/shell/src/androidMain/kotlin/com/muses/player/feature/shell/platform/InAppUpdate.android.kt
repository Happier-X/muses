package com.muses.player.feature.shell.platform

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import java.io.File

/** 通过系统 PackageInstaller 会话提交 APK，由 MusesLauncher 以外的 MyGo 入口触发安装。 */
fun submitUpdateApk(context: Context, file: File, myGo: Boolean = false) {
    val installer = context.packageManager.packageInstaller
    val sessionId = installer.createSession(
        PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(context.packageName)
        },
    )
    try {
        installer.openSession(sessionId).use { session ->
            session.openWrite("base.apk", 0, file.length()).use { output ->
                file.inputStream().use { it.copyTo(output) }
                session.fsync(output)
            }
            val result = Intent(context, UpdateInstallReceiver::class.java).putExtra("myGo", myGo)
            val pending = PendingIntent.getBroadcast(
                context,
                sessionId,
                result,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE,
            )
            session.commit(pending.intentSender)
        }
    } catch (failure: Exception) {
        runCatching { installer.abandonSession(sessionId) }
        throw failure
    }
}
