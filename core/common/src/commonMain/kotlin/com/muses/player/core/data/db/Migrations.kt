package com.muses.player.core.data.db

import androidx.room.migration.Migration
import androidx.sqlite.SQLiteConnection
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

@Serializable
private data class Step(val fromVersion: Int, val statements: List<String>)

private val steps by lazy {
    val raw = requireNotNull(Step::class.java.getResourceAsStream("/muses-room-migrations.json")) { "缺少曲库迁移资源" }
        .bufferedReader().use { it.readText() }
    Json.decodeFromString<List<Step>>(raw).also { rows ->
        check(rows.size == 8 && rows.withIndex().all { (i, step) -> step.fromVersion == i + 1 && step.statements.isNotEmpty() })
    }
}

private fun migration(from: Int) = object : Migration(from, from + 1) {
    override fun migrate(connection: SQLiteConnection) {
        steps[from - 1].statements.forEach { sql -> connection.prepare(sql).use { it.step() } }
    }
}

val MIGRATION_1_2: Migration = migration(1)
val MIGRATION_2_3: Migration = migration(2)
val MIGRATION_3_4: Migration = migration(3)
val MIGRATION_4_5: Migration = migration(4)
val MIGRATION_5_6: Migration = migration(5)
val MIGRATION_6_7: Migration = migration(6)
val MIGRATION_7_8: Migration = migration(7)
val MIGRATION_8_9: Migration = migration(8)
