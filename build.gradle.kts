// 根构建脚本：只声明插件版本（apply false），模块内按需应用
plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.library) apply false
    alias(libs.plugins.android.kmp.library) apply false
    alias(libs.plugins.kotlin.jvm) apply false
    alias(libs.plugins.kotlin.multiplatform) apply false
    alias(libs.plugins.ksp) apply false
}

// JVM 测试直接运行与客户端共用的 Go 实现。
fun registerGoTestHost(name: String, directory: String, modules: Set<String>) {
    val suffix = if (System.getProperty("os.name").startsWith("Windows")) ".exe" else ""
    val host = layout.buildDirectory.file("test-tools/$name$suffix")
    val buildHost = tasks.register<Exec>("build" + name.replaceFirstChar { it.uppercase() } + "Host") {
        inputs.files(fileTree("mygo-client/internal/$directory"), file("mygo-client/go.mod"))
        if (directory == "lyric") inputs.files(fileTree("mygo-client/internal/metadata"), fileTree("mygo-client/internal/contract"))
        outputs.file(host)
        workingDir("mygo-client")
        environment("CGO_ENABLED", "0")
        commandLine("go", "build", "-o", host.get().asFile.absolutePath, "./internal/$directory/testdata/host")
    }
    subprojects {
        if (path in modules) {
            tasks.withType<Test>().configureEach {
                dependsOn(buildHost)
                inputs.file(host)
                systemProperty("muses.test.$name", host.get().asFile.absolutePath)
            }
        }
    }
}
registerGoTestHost("lyrics", "lyric", setOf(":core:common", ":core:media", ":feature:scrape", ":core:data", ":core:webdav", ":core:lxsdk", ":feature:shell"))
registerGoTestHost("transfer", "transfer", setOf(":feature:shell"))
