import java.security.MessageDigest

// Media3's FFmpeg extension with FFmpeg's ALAC decoder, which stock Android
// lacks. None of it is committed: build.sh builds it into the user's cache
// folder and links it here as prebuilt, which `mise android:ffmpeg` runs and
// every Android task depends on.
plugins {
    alias(libs.plugins.android.library)
}

val prebuiltDir = layout.projectDirectory.dir("prebuilt")

android {
    namespace = "com.shishobooks.shisho.ffmpeg"
    compileSdk {
        version = release(37) { minorApiLevel = 1 }
    }

    defaultConfig {
        minSdk = 29
        // Keeps the classes and methods the JNI wrapper finds by name.
        consumerProguardFiles(prebuiltDir.file("proguard-rules.txt"))
    }

    sourceSets.named("main") {
        java.directories.add(prebuiltDir.dir("java").asFile.path)
        jniLibs.directories.add(prebuiltDir.dir("jniLibs").asFile.path)
        // FFmpeg's license and notice, under licenses/ffmpeg.
        assets.directories.add(prebuiltDir.dir("assets").asFile.path)
    }
}

/**
 * Fails with what to run when prebuilt is missing or older than build.sh, or
 * built from another Media3 than the app's, rather than with a missing class
 * or library.
 */
abstract class CheckPrebuilt : DefaultTask() {
    @get:InputFile
    @get:PathSensitive(PathSensitivity.NONE)
    abstract val script: RegularFileProperty

    @get:Internal
    abstract val prebuilt: DirectoryProperty

    @get:Input
    abstract val media3: Property<String>

    @TaskAction
    fun check() {
        val run = "Run `mise android:ffmpeg` (or mobile/android/ffmpeg/build.sh) to build it."
        val dir = prebuilt.get().asFile
        val key = MessageDigest.getInstance("SHA-256").digest(script.get().asFile.readBytes())
            .joinToString("") { "%02x".format(it) }.take(16)
        val built = dir.resolve("key").takeIf { it.isFile }?.readText()?.trim()
        when {
            built == null -> throw GradleException("FFmpeg's ALAC decoder isn't built yet. $run")
            built != key -> throw GradleException("FFmpeg's ALAC decoder was built by an older ffmpeg/build.sh. $run")
        }
        val version = dir.resolve("media3-version").readText().trim()
        if (version != media3.get()) {
            throw GradleException(
                "ffmpeg/build.sh builds Media3 $version's FFmpeg extension, but the app uses Media3 ${media3.get()}: " +
                    "update MEDIA3_VERSION, MEDIA3_COMMIT, and the file checksums in ffmpeg/build.sh.",
            )
        }
    }
}

val checkPrebuilt = tasks.register<CheckPrebuilt>("checkPrebuilt") {
    script.set(layout.projectDirectory.file("build.sh"))
    prebuilt.set(prebuiltDir)
    media3.set(libs.versions.media3)
}
tasks.named("preBuild") { dependsOn(checkPrebuilt) }

dependencies {
    api(libs.media3.decoder)
    implementation(libs.media3.exoplayer)
    // Annotations Media3's own build provides.
    compileOnly(libs.annotation)
    compileOnly(libs.checker.qual)
    compileOnly(libs.kotlin.annotations.jvm)
}
