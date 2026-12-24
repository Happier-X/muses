package com.muses.player.core.scrape.international

import com.muses.player.core.data.repository.SavedData

import com.muses.player.core.scrape.HostNotice
import com.muses.player.core.scrape.HostApi

import kotlinx.serialization.json.*

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.*
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map

const val DEFAULT_LRC_API_URL = "https://api.lrc.cx"

/** 地址与其他应用设置共用 DataStore；公开服务默认可用，也可接无鉴权的自托管服务。 */
class LrcApiSettingsStore(private val dataStore: DataStore<Preferences>) {
    val baseUrl = dataStore.data.map { it[SavedData.lyricsBase] ?: DEFAULT_LRC_API_URL }
    suspend fun readBaseUrl() = baseUrl.first()
    suspend fun setBaseUrl(value: String) {
        val normalized = requireNotNull(HostApi.Search.httpPolicyBase(raw = value, default = DEFAULT_LRC_API_URL)) { HostNotice.LrcAddress.text }
        dataStore.edit { it[SavedData.lyricsBase] = normalized }
    }
}
