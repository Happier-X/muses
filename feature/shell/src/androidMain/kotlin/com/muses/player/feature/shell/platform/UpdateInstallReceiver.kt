package com.muses.player.feature.shell.platform

import com.muses.player.core.scrape.HostNotice

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.widget.Toast

/**
 * PackageInstaller 会话结果（应用内更新）：
 * - PENDING_USER_ACTION：系统要用户确认，拉起确认界面；
 * - SUCCESS：装好后进程通常已被替换，这里兜住非覆盖场景的提示；
 * - 其余：提示失败原因，卡片里的「前往下载页」仍是兜底入口。
 */
class UpdateInstallReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        fun notify(message: String) {
            Toast.makeText(context, message, Toast.LENGTH_LONG).show()
        }
        when (val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                @Suppress("DEPRECATION")
                val confirm = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)
                runCatching { context.startActivity(requireNotNull(confirm).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
                    .onFailure { notify(HostNotice.InstallerOpen.text) }
            }
            else -> notify(com.muses.player.core.scrape.installNotice(status))
        }
    }
}
