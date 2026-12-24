package com.muses.player.core.data.repository

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit

class SettingsRepository(private val dataStore: DataStore<Preferences>) : SettingBindings(dataStore) {
    suspend fun setAiEndpoint(baseUrl: String, model: String, serviceName: String? = null) {
        dataStore.edit { prefs ->
            prefs[SavedData.endpoint] = baseUrl
            prefs[SavedData.model] = model
            serviceName?.let { prefs[SavedData.serviceName] = it }
        }
    }

    suspend fun replaceRecommendationPool(previous: String, snapshot: String): Boolean {
        val key = SavedData.recommendations
        var saved = false
        dataStore.edit { prefs ->
            if (prefs[key].orEmpty() == previous) {
                prefs[key] = snapshot
                saved = true
            }
        }
        return saved
    }
}
