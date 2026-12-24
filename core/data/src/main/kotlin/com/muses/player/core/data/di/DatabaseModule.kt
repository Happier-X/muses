package com.muses.player.core.data.di

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import com.muses.player.core.data.store.createDataStore
import com.muses.player.core.data.store.initDataStoreDir
import org.koin.android.ext.koin.androidContext
import org.koin.dsl.module

val databaseModule = module {
    single<DataStore<Preferences>> {
        initDataStoreDir(androidContext().filesDir)
        createDataStore()
    }
}
