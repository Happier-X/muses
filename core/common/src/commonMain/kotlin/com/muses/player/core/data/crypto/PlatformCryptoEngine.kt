package com.muses.player.core.data.crypto

/** 系统凭据加解密，安卓使用密钥库，Windows 优先使用 DPAPI。 */
expect object PlatformCryptoEngine {
    fun encrypt(plain: ByteArray): ByteArray
    fun decrypt(blob: ByteArray): ByteArray
}
