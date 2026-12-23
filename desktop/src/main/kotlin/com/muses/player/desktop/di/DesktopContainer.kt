package com.muses.player.desktop.di

import com.muses.player.core.data.crypto.PlatformCryptoEngine
import com.muses.player.core.data.db.MusesDatabase
import com.muses.player.core.data.db.createJvmDatabase
import com.muses.player.core.data.platform.PlatformDirs
import com.muses.player.core.data.repository.CredentialsRepository
import com.muses.player.desktop.playback.DesktopErrorLog
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import kotlinx.coroutines.flow.first

/**
 * S2 桌面装配（S3 接线入口；无 Koin/Compose 依赖，纯工厂函数）。
 *
 * 底座复用（S1）：
 * - [createJvmDatabase]：`<appDataDir>/muses.db` 单例（DB 名/迁移链冻结）；
 * - [PlatformDirs.cacheDir]：Go 播放器的音频缓存目录；
 * - [PlatformDirs.errorLogDir]：`crash-latest.txt`（[DesktopErrorLog]）。
 *
 * 凭据：密码经 [PlatformCryptoEngine] 解密后短生命周期持有（见 [DesktopCredentials]）。
 */
object DesktopContainer {

    @Volatile private var database: MusesDatabase? = null

    /** DB 单例（S1 底座，不重复建库）。 */
    fun database(): MusesDatabase =
        database ?: synchronized(this) {
            database ?: createJvmDatabase().also { database = it }
        }

    /**
     * U23：进程级共享 Preferences DataStore 单例——同文件多 DataStore 实例会抛
     * multiple DataStores active，凭据（DesktopCredentials）与设置/播放状态/
     * 最近播放仓库（Koin 绑定）必须共用本实例。
     */
    val settingsStore: androidx.datastore.core.DataStore<androidx.datastore.preferences.core.Preferences> by lazy {
        com.muses.player.core.data.store.createDataStore()
    }

    fun invalidateAudioCache(url: String) {
        runCatching {
            val key = java.security.MessageDigest.getInstance("SHA-256")
                .digest(url.toByteArray()).joinToString("") { "%02x".format(it) }
            java.io.File(PlatformDirs.cacheDir(), "webdav-cache").listFiles()
                ?.filter { it.name.startsWith("$key.") }?.forEach { it.delete() }
        }
    }

    fun credentials(): DesktopCredentials = DesktopCredentials()

    /** 供测试注入内存库/隔离路径后重置单例。 */
    fun resetForTest() {
        synchronized(this) {
            runCatching { database?.close() }
            database = null
        }
    }
}

/**
 * 桌面凭据仓库（对齐安卓侧 `AndroidKeyStoreCredentialsRepository` 语义）：
 * DataStore 存 base64 加密串（key `credential.<sourceId>`），加解密委托 [PlatformCryptoEngine]
 *（DPAPI，失败回退文件密钥，见 S1 jvmMain actual）；明文只在调用方短生命周期内存在。
 *
 * W4 桌面装配（任务 09-05-scrape-kmp）：直接实现 commonMain [CredentialsRepository] 接口，
 * 刮削写回链（WebDavAudioTagFileWriter）无需适配层即可注入。
 */
class DesktopCredentials : CredentialsRepository {

    private companion object {
        // 进程级单实例：同文件（muses_settings）多 DataStore 实例会抛 multiple DataStores active，
        // U23 起统一走 DesktopContainer.settingsStore（凭据/设置/播放状态/最近播放共享）
        val store = DesktopContainer.settingsStore
    }

    override suspend fun savePassword(sourceId: String, password: String) {
        require(password.isNotEmpty()) { "密码不能为空" }
        val encrypted = PlatformCryptoEngine.encrypt(password.toByteArray(Charsets.UTF_8))
        val encoded = java.util.Base64.getEncoder().encodeToString(encrypted)
        store.edit { prefs -> prefs[keyFor(sourceId)] = encoded }
    }

    override suspend fun getPassword(sourceId: String): String? {
        val encoded = store.data.first()[keyFor(sourceId)] ?: return null
        return runCatching {
            String(
                PlatformCryptoEngine.decrypt(java.util.Base64.getDecoder().decode(encoded)),
                Charsets.UTF_8,
            )
        }.getOrNull()
    }

    override suspend fun clearPassword(sourceId: String) {
        store.edit { prefs -> prefs.remove(keyFor(sourceId)) }
    }

    private fun keyFor(sourceId: String) =
        stringPreferencesKey("credential.$sourceId")
}
