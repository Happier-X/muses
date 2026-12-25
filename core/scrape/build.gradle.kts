import org.jetbrains.kotlin.gradle.dsl.JvmTarget

// M3 刮削引擎数据层（任务 08-25-native-m3-scrape-engine）：
// 仅依赖 core:common / kotlinx-serialization / DataStore / coroutines，
// 禁止依赖 Compose、Room 具体类与 Media3（分层铁律见 .trellis/spec/android/index.md）
// W3 KMP 化（任务 09-05-scrape-kmp）：引擎全量已上收 :core:common commonMain
// （text/cover/queue/editmeta/writeback + ScrapeHttp + WebDavClient 接口 + TagPort），
// 本模块缩为安卓装配瘦壳（ScrapeModule Koin + LyricsPorts 适配），依赖 core:common 即可。
plugins {
    alias(libs.plugins.android.library)
}

val generatedScrape = rootProject.layout.buildDirectory.dir("generated/mygo/scrapeAndroid")

android {
    sourceSets["main"].kotlin.srcDir(generatedScrape.get().asFile)
    namespace = "com.muses.player.core.scrape"
    compileSdk = libs.versions.compileSdk.get().toInt()

    defaultConfig {
        minSdk = libs.versions.minSdk.get().toInt()
    }

    compileOptions {
        sourceCompatibility = JavaVersion.toVersion(libs.versions.jvmTarget.get())
        targetCompatibility = JavaVersion.toVersion(libs.versions.jvmTarget.get())
    }
}
tasks.named("preBuild") { dependsOn(rootProject.tasks.named("generateMygoScrapeAndroid")) }

// AGP 9 内置 Kotlin：jvmTarget 默认取 compileOptions.targetCompatibility

dependencies {
    api(project(":core:common"))
    // ScrapeModule 安卓装配残留：AudioTagReader 缓存失效器（audioTagCacheInvalidator）
    implementation(project(":core:data"))
    // 09-05-lyrics-kmp X3：歌词实现随 :core:common jvmShared 同包名传递（scrape→lyrics 无环仍成立）

    implementation(libs.kotlinx.serialization.json)
    implementation(libs.datastore.preferences)
    implementation(libs.kotlinx.coroutines.core)
    // P2a Koin（BOM 统一 4.2.0；android 供 androidContext()）
    implementation(platform(libs.koin.bom))
    implementation(libs.bundles.koin.android.set)
}
