plugins {
    alias(libs.plugins.kotlin.jvm)
    alias(libs.plugins.kotlin.serialization)
    application
}

kotlin {
    jvmToolchain(21)
}

application {
    mainClass = "com.muses.player.engine.EngineHostKt"
}

dependencies {
    testImplementation(kotlin("test"))
    testImplementation(libs.junit)
    implementation(project(":core:common"))
    // 复用旧版曲库、凭据存储和 WebDAV 支持。
    implementation(project(":core:webdav"))
    // 在线音源和候选地址解析。
    implementation(project(":core:lxsdk"))
    implementation(project(":core:search"))
    implementation(project(":feature:shell"))
    implementation(project(":feature:scrape"))

    implementation(libs.koin.core)
    implementation(libs.okhttp)
    implementation(libs.kotlinx.coroutines.core)
    implementation(libs.kotlinx.serialization.json)

    implementation(platform(libs.ktor.bom))
    implementation(libs.ktor.client.cio)
    implementation(libs.room.runtime)
    implementation(libs.sqlite.bundled)
    implementation(libs.datastore.preferences)
    implementation(libs.jna)
    implementation(libs.jna.platform)
    implementation(libs.jaudiotagger)
}
