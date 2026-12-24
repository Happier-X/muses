// 根构建脚本：只声明插件版本（apply false），模块内按需应用
plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.library) apply false
    alias(libs.plugins.android.kmp.library) apply false
    alias(libs.plugins.kotlin.jvm) apply false
    alias(libs.plugins.kotlin.multiplatform) apply false
    alias(libs.plugins.ksp) apply false
}

// 在宿主 JVM 测试里使用与客户端相同的 Go 解析器。
val lyricHost = layout.buildDirectory.file("test-tools/lyrics" + if (System.getProperty("os.name").startsWith("Windows")) ".exe" else "")
val buildLyricHost = tasks.register<Exec>("buildLyricHost") {
    inputs.files(fileTree("mygo-client/internal/lyric"), file("mygo-client/go.mod"))
    outputs.file(lyricHost)
    workingDir("mygo-client")
    environment("CGO_ENABLED", "0")
    commandLine("go", "build", "-o", lyricHost.get().asFile.absolutePath, "./internal/lyric/testdata/host")
}
subprojects {
    if (path in setOf(":core:common", ":core:media", ":feature:scrape")) {
        tasks.withType<Test>().configureEach {
            dependsOn(buildLyricHost)
            inputs.file(lyricHost)
            systemProperty("muses.test.lyrics", lyricHost.get().asFile.absolutePath)
        }
    }
}
