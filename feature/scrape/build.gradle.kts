plugins {
    alias(libs.plugins.android.kmp.library)
    alias(libs.plugins.kotlin.multiplatform)
    alias(libs.plugins.kotlin.serialization)
}

kotlin {
    jvm()

    android {
        namespace = "com.muses.player.feature.scrape"
        compileSdk = libs.versions.compileSdk.get().toInt()
        minSdk = libs.versions.minSdk.get().toInt()
    }

    sourceSets {
        commonMain.get().kotlin.srcDir(rootProject.tasks.named("generateMygoReview"))
        commonTest.get().kotlin.srcDir("../../core/common/src/jvmTest/kotlin/com/muses/player/core/lyrics/fixture")
        commonTest.get().kotlin.srcDir(rootProject.tasks.named("generateMygoReviewTest"))
        commonMain.dependencies {
            implementation(project(":core:common"))
            implementation(libs.kotlinx.coroutines.core)
            implementation(libs.kotlinx.serialization.json)
            implementation(libs.datastore.preferences)
            implementation(libs.koin.core)
        }

        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation(libs.kotlinx.coroutines.test)
            implementation(libs.datastore.preferences)
        }
    }
}
