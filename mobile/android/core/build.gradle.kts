import org.jetbrains.kotlin.gradle.dsl.JvmTarget

// Everything of the app that doesn't need Android: the HTTP layer, the copy
// of the catalog, and syncing. Its tests run on the JVM, with no Android SDK
// or emulator.
plugins {
    alias(libs.plugins.kotlin.jvm)
    alias(libs.plugins.kotlin.serialization)
}

kotlin {
    jvmToolchain(21)
    compilerOptions {
        // Android's own classes are Java 17's at most: without this, the
        // compiler picks members only newer ones have, such as Java 21's
        // List.removeLast, which fails on a device.
        jvmTarget = JvmTarget.JVM_17
        freeCompilerArgs.add("-Xjdk-release=17")
    }
}

java {
    targetCompatibility = JavaVersion.VERSION_17
}

dependencies {
    api(project(":api"))
    api(libs.coroutines.core)
    api(libs.okhttp)
    // SQLite built with the app: Android 10's lacks FTS5, UPSERT, window
    // functions, and JSON. On the JVM, the tests run on the same SQLite.
    api(libs.sqlite.bundled)
    // Brotli, inside WOFF2 fonts (Woff2).
    implementation(libs.brotli.dec)
    testImplementation(kotlin("test"))
    testImplementation(libs.coroutines.test)
    testImplementation(libs.mockwebserver)
}

tasks.test {
    useJUnitPlatform()
    // The tests' temp folder, in the build rather than the system's, which
    // has to be empty once they pass: a test deletes what it makes, through
    // TempFiles. Emptied first, in case a run was killed partway.
    val temp = layout.buildDirectory.dir("test-temp").get().asFile
    systemProperty("java.io.tmpdir", temp.path)
    doFirst {
        temp.deleteRecursively()
        temp.mkdirs()
    }
    doLast {
        val left = temp.list().orEmpty().sorted()
        check(left.isEmpty()) { "Tests left these in their temp folder, $temp, rather than deleting them through TempFiles: $left" }
    }
}
