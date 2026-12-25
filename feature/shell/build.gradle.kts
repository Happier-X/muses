// 下载、同步与安卓更新安装等后台服务；界面已统一由 MyGo 绘制。
plugins {
    alias(libs.plugins.android.kmp.library)
    alias(libs.plugins.kotlin.multiplatform)
    alias(libs.plugins.kotlin.serialization)
}

kotlin {
    jvm()

    android {
        namespace = "com.muses.player.feature.shell"
        compileSdk = libs.versions.compileSdk.get().toInt()
        minSdk = libs.versions.minSdk.get().toInt()
    }

    sourceSets {
        commonMain.dependencies {
            implementation(project(":core:common"))
            implementation(libs.kotlinx.serialization.json)
            implementation(libs.kotlinx.coroutines.core)
            implementation(libs.koin.core)
        }

        val jvmShared = create("jvmShared") {
            kotlin.srcDir(rootProject.tasks.named("generateMygoShell"))
            dependsOn(commonMain.get())
            dependencies {
                implementation(project(":core:lxsdk"))
                implementation(libs.okhttp)
                implementation(libs.datastore.preferences)
            }
        }
        jvmMain.get().dependsOn(jvmShared)
        jvmMain.get().kotlin.srcDir(rootProject.tasks.named("generateMygoShellJvm"))
        jvmTest.get().kotlin.srcDir("../../core/common/src/jvmTest/kotlin/com/muses/player/core/lyrics/fixture")
        jvmTest.get().kotlin.srcDir(rootProject.tasks.named("generateMygoShellTest"))
        jvmTest.dependencies {
            implementation(kotlin("test"))
            implementation(libs.kotlinx.coroutines.test)
            implementation(libs.okhttp.mockwebserver)
            implementation(project(":core:lxsdk"))
            implementation(libs.datastore.preferences)
        }
        androidMain.get().dependsOn(jvmShared)
        androidMain.get().kotlin.srcDir(rootProject.tasks.named("generateMygoShellAndroid"))
    }
}
