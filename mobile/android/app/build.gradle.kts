import org.gradle.api.file.ConfigurableFileCollection
import org.gradle.api.provider.MapProperty
import org.gradle.api.provider.SetProperty

// The app itself: its screens, in Jetpack Compose, and what needs Android.
plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.aboutlibraries.android)
}

android {
    namespace = "com.shishobooks.shisho"
    compileSdk {
        version = release(37) { minorApiLevel = 1 }
    }

    defaultConfig {
        applicationId = "com.shishobooks.shisho"
        minSdk = 29
        targetSdk = 36
        versionCode = 1
        versionName = "0.1.0"
    }

    // The release key is never in the repository: where it's used, as in CI,
    // its file and passwords come from the environment. Without it, a release
    // build isn't signed.
    val keystore = providers.environmentVariable("SHISHO_ANDROID_KEYSTORE")
    signingConfigs {
        if (keystore.isPresent) {
            create("release") {
                storeFile = file(keystore.get())
                storePassword = providers.environmentVariable("SHISHO_ANDROID_KEYSTORE_PASSWORD").orNull
                keyAlias = providers.environmentVariable("SHISHO_ANDROID_KEY_ALIAS").orNull
                keyPassword = providers.environmentVariable("SHISHO_ANDROID_KEY_PASSWORD").orNull
            }
        }
    }

    buildTypes {
        // Debug builds install beside the store's app, as Shisho Dev.
        debug {
            applicationIdSuffix = ".dev"
        }
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
            signingConfig = signingConfigs.findByName("release")
        }
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    lint {
        warningsAsErrors = true
        // Versions are bumped on purpose, not whenever a newer one is out.
        disable += setOf("GradleDependency", "AndroidGradlePluginVersion", "NewerVersionAvailable", "OldTargetApi")
    }
}

kotlin {
    jvmToolchain(21)
}

// The libraries the app ships and their licenses, as res/raw/aboutlibraries
// for the Acknowledgements screen, from what each variant really bundles.
aboutLibraries {
    // Builds never reach the network for it, so it records each library's
    // license by id only; the texts are the app's assets, under licenses.
    offlineMode = true
    collect {
        // BOMs only pin versions: nothing of theirs ships.
        includePlatform = false
    }
    export {
        excludeFields.addAll("developers", "funding", "organization", "scm", "description")
    }
    license {
        // A library under any other license fails the build, so what it
        // asks for is looked at before it ships. One allowed here needs its
        // text in assets/licenses/<id>.txt, which checkLicenseTexts checks.
        strictMode = com.mikepenz.aboutlibraries.plugin.StrictMode.FAIL
        allowedLicenses.addAll("Apache-2.0")
    }
    library {
        duplicationMode = com.mikepenz.aboutlibraries.plugin.DuplicateMode.MERGE
        mergePlatformArtifacts = true
    }
}

/** Fails when a license the libraries may have has no text for the Acknowledgements screen to show. */
abstract class CheckLicenseTexts : DefaultTask() {
    @get:Input
    abstract val licenses: SetProperty<String>

    @get:InputDirectory
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val texts: DirectoryProperty

    @TaskAction
    fun check() {
        val missing = licenses.get().filterNot { texts.get().file("$it.txt").asFile.let { text -> text.isFile && text.readText().isNotBlank() } }
        if (missing.isNotEmpty()) {
            throw GradleException("Add the text of ${missing.joinToString()} to app/src/main/assets/licenses, as <id>.txt.")
        }
    }
}

val checkLicenseTexts = tasks.register<CheckLicenseTexts>("checkLicenseTexts") {
    licenses.set(aboutLibraries.license.allowedLicenses)
    texts.set(layout.projectDirectory.dir("src/main/assets/licenses"))
}
tasks.named("preBuild") { dependsOn(checkLicenseTexts) }

composeCompiler {
    // Core's models are immutable, which Compose can't see without its
    // compiler running on them.
    stabilityConfigurationFiles.add(layout.projectDirectory.file("compose-stability.conf"))
}

/**
 * Copies files the iOS app holds, the brand's and its fonts' licenses, under
 * the names Android's resources and assets need, so both apps ship the same
 * ones.
 */
abstract class CopyBrandResources : DefaultTask() {
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.NONE)
    abstract val sources: ConfigurableFileCollection

    /** Each file's path under res, by its name in sources. */
    @get:Input
    abstract val names: MapProperty<String, String>

    @get:OutputDirectory
    abstract val into: DirectoryProperty

    @TaskAction
    fun copy() {
        val root = into.get().asFile
        root.deleteRecursively()
        for (file in sources) {
            file.copyTo(root.resolve(names.get().getValue(file.name)), overwrite = true)
        }
    }
}

androidComponents {
    onVariants { variant ->
        val ios = layout.projectDirectory.dir("../../ios/Shisho/Resources")
        val logo = if (variant.buildType == "debug") "LogoDev" else "Logo"
        val files = mapOf(
            "Fonts/Geist.ttf" to "font/geist.ttf",
            "Fonts/GeistMono.ttf" to "font/geist_mono.ttf",
            "Fonts/ShishoWordmark-Bold.ttf" to "font/shisho_wordmark.ttf",
            "Fonts/ShishoWordmarkJP-Regular.ttf" to "font/shisho_wordmark_jp.ttf",
            "Assets.xcassets/$logo.imageset/$logo.png" to "drawable-nodpi/logo.png",
        )
        val copy = tasks.register<CopyBrandResources>("copy${variant.name.replaceFirstChar(Char::uppercase)}BrandResources") {
            sources.from(files.keys.map { ios.file(it) })
            names.set(files.mapKeys { it.key.substringAfterLast('/') })
        }
        variant.sources.res?.addGeneratedSourceDirectory(copy, CopyBrandResources::into)
        // Each font's license, beside it in the iOS app as <Font>-OFL.txt,
        // for the Acknowledgements screen (core's Acknowledgements.FONTS).
        val licenses = files.keys.filter { it.startsWith("Fonts/") }.associate {
            val license = it.substringBeforeLast('.').substringBefore('-') + "-OFL.txt"
            license to "licenses/fonts/${license.substringAfterLast('/')}"
        }
        val copyLicenses = tasks.register<CopyBrandResources>("copy${variant.name.replaceFirstChar(Char::uppercase)}FontLicenses") {
            sources.from(licenses.keys.map { ios.file(it) })
            names.set(licenses.mapKeys { it.key.substringAfterLast('/') })
        }
        variant.sources.assets?.addGeneratedSourceDirectory(copyLicenses, CopyBrandResources::into)
    }
}

dependencies {
    implementation(project(":core"))
    implementation(project(":ffmpeg"))
    implementation(platform(libs.compose.bom))
    implementation(libs.activity.compose)
    implementation(libs.compose.foundation)
    implementation(libs.compose.material3)
    implementation(libs.compose.ui)
    implementation(libs.core.ktx)
    implementation(libs.core.splashscreen)
    implementation(libs.coroutines.android)
    implementation(libs.lifecycle.process)
    implementation(libs.lifecycle.runtime.compose)
    implementation(libs.media3.exoplayer)
    implementation(libs.media3.okhttp)
    implementation(libs.media3.session)
    implementation(libs.navigation3.runtime)
    implementation(libs.navigation3.ui)
    implementation(libs.serialization.json)
    implementation(libs.work.runtime)
}
