plugins {
    alias(libs.plugins.android.library)
}

val generatedData = rootProject.layout.buildDirectory.dir("generated/mygo/data")

android {
    sourceSets["main"].kotlin.srcDir(generatedData.get().asFile)
    sourceSets["test"].kotlin.srcDir("../common/src/jvmTest/kotlin/com/muses/player/core/lyrics/fixture")
    namespace = "com.muses.player.core.data"
    compileSdk = libs.versions.compileSdk.get().toInt()

    defaultConfig {
        minSdk = libs.versions.minSdk.get().toInt()
    }

    compileOptions {
        sourceCompatibility = JavaVersion.toVersion(libs.versions.jvmTarget.get())
        targetCompatibility = JavaVersion.toVersion(libs.versions.jvmTarget.get())
    }

    testOptions {
        unitTests {
            isIncludeAndroidResources = true
            isReturnDefaultValues = true
        }
    }
}
tasks.named("preBuild") { dependsOn(rootProject.tasks.named("generateMygoData")) }

// AGP 9 内置 Kotlin：jvmTarget 默认取 compileOptions.targetCompatibility

dependencies {
    api(project(":core:common"))

    // P2a Koin（BOM 统一 4.2.0）
    implementation(platform(libs.koin.bom))
    implementation(libs.bundles.koin.android.set)
    implementation(libs.kotlinx.coroutines.core)

    implementation(libs.datastore.preferences)
    implementation(libs.kotlinx.serialization.json)

    // OkHttp（AudioTagReader 下载 WebDAV 文件）
    implementation(libs.okhttp)
    
    

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(libs.robolectric)
    testImplementation(libs.androidx.test.core)
}
