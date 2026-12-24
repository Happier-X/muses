// 宿主负责模型配置、凭据访问、对话请求和刮削匹配。
// MyGo 客户端负责推荐画像、候选筛选、平台匹配和排序。
plugins {
    alias(libs.plugins.android.kmp.library)
    alias(libs.plugins.kotlin.multiplatform)
    alias(libs.plugins.kotlin.serialization)
}

kotlin {
    jvm()

    android {
        namespace = "com.muses.player.core.ai"
        compileSdk = libs.versions.compileSdk.get().toInt()
        minSdk = libs.versions.minSdk.get().toInt()
        withHostTest { }
    }

    sourceSets {
        // jvmShared 中间层：androidMain 与 jvmMain 共同 dependsOn（Koin 装配一份双端共用）
        val jvmShared = create("jvmShared") {
            dependsOn(commonMain.get())
            dependencies {
                implementation(libs.koin.core)
            }
        }
        jvmMain.get().dependsOn(jvmShared)
        androidMain.get().dependsOn(jvmShared)

        commonMain.dependencies {
            implementation(libs.kotlinx.coroutines.core)
            implementation(libs.kotlinx.serialization.json)
            implementation(libs.ktor.client.core)
            implementation(libs.ktor.client.cio)
            // 推荐配置与凭据接口来自 :core:common
            api(project(":core:common"))
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation(libs.kotlinx.coroutines.test)
            implementation(libs.ktor.client.mock)
        }
    }
}
// koin-core（jvmShared AiModule 消费）版本经 Koin BOM 统一（4.2.0，同 :core:common）
dependencies {
    add("jvmSharedImplementation", platform(libs.koin.bom))
}
