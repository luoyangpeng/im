pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "im-demo-android"
include(":app")
// SDK 以源码模块方式引用仓库内 sdks/android，免发布即可跑通
include(":sdk")
project(":sdk").projectDir = File("../../sdks/android")
