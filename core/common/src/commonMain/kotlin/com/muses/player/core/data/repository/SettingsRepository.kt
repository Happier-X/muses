package com.muses.player.core.data.repository

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey

class SettingsRepository(private val dataStore: DataStore<Preferences>) : SettingBindings(dataStore) {
    suspend fun setAiEndpoint(baseUrl: String, model: String, serviceName: String? = null) {
        dataStore.edit { prefs ->
            prefs[stringPreferencesKey("ai_base_url")] = baseUrl
            prefs[stringPreferencesKey("ai_model")] = model
            serviceName?.let { prefs[stringPreferencesKey("ai_service_name")] = it }
        }
    }

    suspend fun replaceRecommendationPool(previous: String, snapshot: String): Boolean {
        val key = stringPreferencesKey("ai_daily_recommend")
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
