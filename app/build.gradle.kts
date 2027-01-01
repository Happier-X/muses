plugins {
    alias(libs.plugins.android.application)
}

val platformOutput = layout.buildDirectory.dir("generated/mygo/platform")
val platformBindings = tasks.register<Exec>("generatePlatformBindings") {
    inputs.files(rootProject.fileTree("mygo-client/cmd/hostbindings"), rootProject.fileTree("mygo-client/internal/contract"), rootProject.file("mygo-client/go.mod"))
    inputs.files(listOf("audio", "overlay", "catalog").map { rootProject.file("mygo-client/${it}_android.go") })
    outputs.dir(platformOutput)
    workingDir(rootProject.file("mygo-client"))
    environment("CGO_ENABLED", "0")
    commandLine("go", "run", "./cmd/hostbindings", platformOutput.get().file("PlatformBridge.kt").asFile.absolutePath, "android")
}
tasks.named("preBuild") { dependsOn(platformBindings) }

android {
    namespace = "com.muses.player"
    val generated = layout.buildDirectory.dir("mygo").get().asFile
    sourceSets.getByName("main") {
        kotlin.srcDirs(generated.resolve("host"), platformOutput.get().asFile)
        jniLibs.srcDir(generated.resolve("jniLibs"))
    }
    compileSdk = libs.versions.compileSdk.get().toInt()
    // QuickJS 还附带 32 位 x86 库，该架构没有对应的 MyGo 主库。
    packaging.jniLibs.excludes += "lib/x86/**"

    // 本地默认只构建已有架构，发布时同时生成旧版更新器需要的通用包。
    if (providers.gradleProperty("musesSplitApks").orNull == "true") {
        splits {
            abi {
                isEnable = true
                reset()
                include("arm64-v8a", "armeabi-v7a", "x86_64")
                isUniversalApk = true
            }
        }
    }

    defaultConfig {
        minSdk = libs.versions.minSdkApp.get().toInt()
        targetSdk = libs.versions.targetSdk.get().toInt()
        versionCode = (findProperty("android.injected.versionCode") as String?)?.toInt() ?: 1
        versionName = (findProperty("android.injected.versionName") as String?) ?: "0.5.1"
    }

    androidResources {
        localeFilters += listOf("zh-rCN", "en")
    }

    flavorDimensions += "channel"
    productFlavors {
        create("muses") {
            dimension = "channel"
            applicationId = "com.muses.player"
        }
        create("miui") {
            dimension = "channel"
            applicationId = "com.miui.player"
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.toVersion(libs.versions.jvmTarget.get())
        targetCompatibility = JavaVersion.toVersion(libs.versions.jvmTarget.get())
    }

    buildFeatures {
        buildConfig = true
    }
}

// 发布包同时压缩字节码和原生库，交由系统在安装时处理。调试包保留默认布局。
androidComponents.onVariants(androidComponents.selector().withBuildType("release")) { variant ->
    variant.packaging.dex.useLegacyPackaging.set(true)
    variant.packaging.jniLibs.useLegacyPackaging.set(true)
}

// 只在真正构建安卓应用任务时校验 MyGo 产物，避免 :engine-host 等其它模块被牵连。
gradle.taskGraph.whenReady {
    val buildingApp = allTasks.any { it.project.path == project.path }
    if (buildingApp) {
        val generated = layout.buildDirectory.dir("mygo").get().asFile
        check(generated.resolve("jniLibs/arm64-v8a/libmygoapp.so").isFile &&
            generated.resolve("host/MyGoActivity.kt").isFile) {
            "请先运行 mygo-client/android.ps1 构建 MyGo 安卓原生库与宿主"
        }
    }
}

dependencies {
    implementation(project(":core:common"))
    implementation(project(":core:data"))
    implementation(project(":core:webdav"))
    implementation(project(":core:media"))
    implementation(project(":core:lxsdk"))
    implementation(project(":core:scrape"))
    implementation(project(":feature:scrape"))
    implementation(project(":feature:shell"))

    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.activity)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.kotlinx.coroutines.android)
    implementation("androidx.webkit:webkit:1.14.0")
    implementation("com.google.android.material:material:1.13.0")
    implementation(libs.kotlinx.serialization.json)

    implementation(platform(libs.koin.bom))
    implementation(libs.bundles.koin.android.set)
    implementation(libs.work.runtime.ktx)
    implementation(libs.jaudiotagger)

    testImplementation(libs.junit)
}
