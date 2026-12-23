// Muses 原生工程（M1）— 模块结构见父任务 design.md 第 1 节
pluginManagement {
    repositories {
        google {
            content {
                includeGroupByRegex("com\\.android.*")
                includeGroupByRegex("com\\.google.*")
                includeGroupByRegex("androidx.*")
            }
        }
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "muses-native"

include(":app")
include(":core:common")
include(":core:data")
include(":core:webdav")
include(":core:media")
include(":core:scrape")
// 洛雪自定义音源脚本引擎（纯引擎层：QuickJS + Ktor，不碰 UI/播放）
include(":core:lxsdk")

// 在线搜索（各平台官方接口直连，为在线音源提供 songmid）
include(":core:search")
// AI 推荐（曲库画像 → LLM → 歌名/歌手 → 平台匹配，供首页「猜你喜欢」）
include(":core:ai")
include(":feature:scrape")
include(":feature:sources")

// 下载、同步与更新安装等后台服务（界面已统一由 MyGo 绘制）
include(":feature:shell")

// Windows 曲库、凭据和 WebDAV 支持。
include(":desktop")

// Windows 上仍由 MyGo 调用的后台服务。
include(":engine-host")
