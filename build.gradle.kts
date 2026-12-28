// 根构建脚本：只声明插件版本（apply false），模块内按需应用
plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.library) apply false
    alias(libs.plugins.android.kmp.library) apply false
    alias(libs.plugins.kotlin.jvm) apply false
    alias(libs.plugins.kotlin.multiplatform) apply false
}

// JVM 测试直接运行与客户端共用的 Go 实现。
fun registerGoTestHost(name: String, directory: String, modules: Set<String>) {
    val suffix = if (System.getProperty("os.name").startsWith("Windows")) ".exe" else ""
    val host = layout.buildDirectory.file("test-tools/$name$suffix")
    val buildHost = tasks.register<Exec>("build" + name.replaceFirstChar { it.uppercase() } + "Host") {
        inputs.files(fileTree("mygo-client/internal/$directory"), file("mygo-client/go.mod"))
        inputs.files(fileTree("mygo-client/internal/contract"))
        if (directory == "lyric") inputs.files(fileTree("mygo-client/internal/metadata"))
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

// 宿主适配器按实际依赖的模块生成，公共代码和 JVM 服务分开编译。
for (scope in listOf("review", "shell", "services", "sources", "scripts", "engine",
    "webdav", "webdavAndroid", "data", "scrapeAndroid", "shellAndroid", "shellJvm", "coreJvm", "coreAndroid",
    "coreTest", "shellTest", "reviewTest", "webdavTest")) {
    tasks.register<Exec>("generateMygo" + scope.replaceFirstChar { it.uppercase() }) {
        val dest = layout.buildDirectory.dir("generated/mygo/$scope")
        inputs.files(fileTree("mygo-client/cmd/hostbindings"), fileTree("mygo-client/internal/contract"), file("mygo-client/go.mod"))
        if (scope == "shell") inputs.files(fileTree("mygo-client/internal/syncpolicy"))
        inputs.property("scope", scope)
        outputs.dir(dest)
        workingDir("mygo-client")
        environment("CGO_ENABLED", "0")
        commandLine("go", "run", "./cmd/hostbindings", dest.get().asFile.absolutePath, "adapters", scope)
    }
}
