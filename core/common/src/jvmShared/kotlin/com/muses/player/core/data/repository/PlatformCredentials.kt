package com.muses.player.core.data.repository

import com.muses.player.core.scrape.HostNotice

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.muses.player.core.data.crypto.PlatformCryptoEngine
import java.util.Base64
import kotlinx.coroutines.flow.first

/** 系统凭据桥，两端沿用原有密钥和存储键。 */
class PlatformCredentials(
    private val dataStore: DataStore<Preferences>,
    private val encrypt: (ByteArray) -> ByteArray = PlatformCryptoEngine::encrypt,
    private val decrypt: (ByteArray) -> ByteArray = PlatformCryptoEngine::decrypt,
) : CredentialsRepository {

    override suspend fun savePassword(sourceId: String, password: String) {
        require(password.isNotEmpty()) { HostNotice.EmptyPassword.text }
        val encrypted = encrypt(password.toByteArray(Charsets.UTF_8))
        val encoded = Base64.getEncoder().encodeToString(encrypted)
        dataStore.edit { prefs -> prefs[keyFor(sourceId)] = encoded }
    }

    override suspend fun getPassword(sourceId: String): String? {
        val encoded = dataStore.data.first()[keyFor(sourceId)] ?: return null
        return runCatching {
            String(decrypt(Base64.getDecoder().decode(encoded)), Charsets.UTF_8)
        }.getOrNull()
    }

    override suspend fun clearPassword(sourceId: String) {
        dataStore.edit { prefs -> prefs.remove(keyFor(sourceId)) }
    }

    private fun keyFor(sourceId: String) = stringPreferencesKey("credential.$sourceId")
}
