// The Shisho app for Android (ADR 0021): the API types generated from the Go
// structs (:api), everything that doesn't need Android (:core), FFmpeg's ALAC
// decoder (:ffmpeg), and the app itself (:app).
pluginManagement {
    repositories {
        google()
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

rootProject.name = "shisho"
include(":api", ":core", ":ffmpeg", ":app")
