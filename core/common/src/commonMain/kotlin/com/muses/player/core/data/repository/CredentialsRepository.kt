package com.muses.player.core.data.repository

/**
 * WebDAV 等敏感凭据存取（密码 Keystore 加密后落盘，明文只在调用方短生命周期内存在）。
 * 两端由 PlatformCredentials 桥接原有系统密钥和加密偏好存储。
 */
interface CredentialsRepository {
    suspend fun savePassword(sourceId: String, password: String)

    /** 返回解密后的密码副本；未存储返回 null。禁止写入日志/状态流/持久化数据。 */
    suspend fun getPassword(sourceId: String): String?

    suspend fun clearPassword(sourceId: String)
}
