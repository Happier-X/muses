plugins {
    alias(libs.plugins.android.library)
}

val jniOutput = layout.buildDirectory.dir("generated/mygo/jni")
val jniBindings = tasks.register<Exec>("generateJniBindings") {
    val output = jniOutput
    inputs.files(rootProject.fileTree("mygo-client/cmd/hostbindings"), rootProject.fileTree("mygo-client/internal/contract"), rootProject.file("mygo-client/go.mod"))
    inputs.files(listOf("audio", "overlay", "catalog").map { rootProject.file("mygo-client/${it}_android.go") })
    outputs.dir(output)
    // 整个模型包迁出时，生成器不会再写对应文件，需移除上轮遗留的绑定。
    doFirst {
        output.get().asFile.listFiles()?.filter { it.isFile && it.extension == "kt" }?.forEach {
            check(it.delete()) { "无法移除旧绑定 ${it.name}" }
        }
    }
    workingDir(rootProject.file("mygo-client"))
    environment("CGO_ENABLED", "0")
    commandLine("go", "run", "./cmd/hostbindings", output.get().file("OverlayNative.kt").asFile.absolutePath, "jni")
}

tasks.named("preBuild") { dependsOn(jniBindings) }

android {
    sourceSets["main"].kotlin.srcDir(jniOutput.get().asFile)
    sourceSets["test"].kotlin.srcDir("../common/src/jvmTest/kotlin/com/muses/player/core/lyrics/fixture")
    namespace = "com.muses.player.core.media"
    compileSdk = libs.versions.compileSdk.get().toInt()

    defaultConfig {
        minSdk = libs.versions.minSdk.get().toInt()
    }

    compileOptions {
        sourceCompatibility = JavaVersion.toVersion(libs.versions.jvmTarget.get())
        targetCompatibility = JavaVersion.toVersion(libs.versions.jvmTarget.get())
    }
}

// AGP 9 内置 Kotlin：jvmTarget 默认取 compileOptions.targetCompatibility

dependencies {
    api(project(":core:common"))
    implementation(project(":core:data"))
    // WebDAV 库扫描：复用 WebDavClient（PROPFIND/GET）与 WebDavAudioCache（下载缓存/播放预热）
    implementation(project(":core:webdav"))

    implementation(libs.kotlinx.coroutines.core)
    implementation(libs.kotlinx.serialization.json)
    // P2a Koin（BOM 统一 4.2.0；android 供 androidContext()）
    implementation(platform(libs.koin.bom))
    implementation(libs.bundles.koin.android.set)

    // Media3 播放栈（PlaybackService 在阶段 3 实现）
    api(libs.media3.exoplayer)
    api(libs.media3.session)
    api(libs.media3.common)
    implementation(libs.media3.datasource.okhttp)
    implementation(libs.media3.datasource)

    // 本地库扫描：MediaStore + jaudiotagger 标签
    implementation(libs.jaudiotagger)

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(libs.robolectric)
    testImplementation(libs.androidx.test.core)
}
