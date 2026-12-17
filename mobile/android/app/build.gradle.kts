import com.android.build.api.artifact.SingleArtifact
import org.gradle.api.artifacts.component.ModuleComponentIdentifier
import org.gradle.api.attributes.Attribute
import org.gradle.api.file.ConfigurableFileCollection
import org.gradle.api.provider.ListProperty
import org.gradle.api.provider.MapProperty
import org.gradle.api.provider.SetProperty
import java.util.zip.ZipFile
import javax.inject.Inject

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
        // Google Play's upload workflow sets the version code to its run
        // number (.github/workflows/play.yml), so every upload is higher
        // than the last, as Play requires. Local builds keep 1.
        versionCode = providers.gradleProperty("shisho.versionCode").map(String::toInt).getOrElse(1)
        // The version in development, which Google Play's builds carry.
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

    // SQLite's uint collation, which core's Database loads into every
    // connection (UintCollation), built with the NDK FFmpeg's build pins
    // (NDK_VERSION in ffmpeg/build.sh), so one NDK builds both.
    ndkVersion = providers.fileContents(rootProject.layout.projectDirectory.file("ffmpeg/build.sh")).asText.get()
        .lineSequence().firstNotNullOf { Regex("^NDK_VERSION=(\\S+)$").find(it)?.groupValues?.get(1) }
    externalNativeBuild {
        cmake {
            path = file("../uint/CMakeLists.txt")
            // In the build folder, which is ignored and cleaned, not in .cxx.
            buildStagingDirectory = layout.buildDirectory.dir("cxx").get().asFile
        }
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
        // MIT is allowed library by library: its text there is its terms
        // alone, and each MIT library's copyright line goes in core's
        // Acknowledgements.copyrights, which nothing else would check.
        strictMode = com.mikepenz.aboutlibraries.plugin.StrictMode.FAIL
        allowedLicenses.addAll("Apache-2.0")
        allowedLicensesMap.put("MIT", listOf("org.brotli:dec"))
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
    licenses.set(aboutLibraries.license.allowedLicenses.zip(aboutLibraries.license.allowedLicensesMap) { all, some -> all + some.keys })
    texts.set(layout.projectDirectory.dir("src/main/assets/licenses"))
}
tasks.named("preBuild") { dependsOn(checkLicenseTexts) }

/**
 * Fails when the APK holds a font, a script, or a native library that
 * neither comes from a library the AboutLibraries plugin records nor is
 * claimed, so nothing ships without its entry on the Acknowledgements
 * screen. A claim that matches nothing fails too, so the claims stay true,
 * and so does a claimed file's license text missing from the APK.
 */
abstract class CheckAcknowledged : DefaultTask() {
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val apk: DirectoryProperty

    /** The native libraries, assets, and resources of the Maven libraries the variant ships. */
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val libraryJni: ConfigurableFileCollection

    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val libraryAssets: ConfigurableFileCollection

    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val libraryRes: ConfigurableFileCollection

    /** Paths in the APK, where "*" stands for any name within a folder. */
    @get:Input
    abstract val claimed: ListProperty<String>

    /** The claimed files' license texts, by their paths in the APK, which must ship with them. */
    @get:Input
    abstract val claimedLicenses: ListProperty<String>

    @TaskAction
    fun check() {
        val fromLibraries = buildSet {
            for ((roots, prefix) in listOf(libraryJni to "lib/", libraryAssets to "assets/", libraryRes to "res/")) {
                for (root in roots.filter { it.isDirectory }) {
                    root.walk().filter { it.isFile }.forEach { add(prefix + it.relativeTo(root).invariantSeparatorsPath) }
                }
            }
        }
        val claims = claimed.get().associateWith { claim -> Regex(claim.split("*").joinToString("[^/]*") { Regex.escape(it) }) }
        val sizes = apk.get().asFile.walk().filter { it.extension == "apk" }
            .flatMap { file -> ZipFile(file).use { zip -> zip.entries().toList().map { it.name to it.size } } }.toMap()
        val shipped = sizes.keys
        val unclaimed = shipped.filter { path ->
            path.substringAfterLast('.', "").lowercase() in CHECKED && path !in fromLibraries && claims.values.none { it.matches(path) }
        }.sorted()
        val unused = claims.filter { (_, pattern) -> shipped.none(pattern::matches) }.keys
        val missing = claimedLicenses.get().filter { (sizes[it] ?: 0L) <= 0L }
        val problems = unclaimed.map { "$it ships with no Acknowledgements entry" } +
            unused.map { "the claim $it matches nothing in the APK" } +
            missing.map { "$it, a claimed file's license, isn't in the APK or is empty" }
        if (problems.isNotEmpty()) {
            throw GradleException(
                problems.joinToString("\n") + "\nAdd an entry to core's Acknowledgements with its license text in assets/licenses, " +
                    "then claim its files in checkAcknowledged's claimed (app/build.gradle.kts); remove a claim whose files are gone.",
            )
        }
    }

    private companion object {
        /** The kinds of file someone else's work ships as, beside the code the AboutLibraries plugin records. */
        val CHECKED = setOf("so", "ttf", "otf", "ttc", "woff", "woff2", "js", "mjs", "css", "html", "wasm")
    }
}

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

/**
 * Copies the reader's web page from the iOS app, with the web reader's
 * foliate-js and bundled fonts, into assets as ReaderWeb/, foliate/, and
 * fonts/, as the iOS app bundles them, so the page imports
 * ../foliate/view.js and loads fonts/ the same way in both (ADR 0026). The
 * fonts only Android needs, in app/fonts, join the web reader's in fonts/.
 */
abstract class CopyReaderAssets : DefaultTask() {
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val reader: DirectoryProperty

    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val foliate: DirectoryProperty

    /** Folders of font folders, each holding a font's files and its OFL.txt. */
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val fonts: ConfigurableFileCollection

    @get:OutputDirectory
    abstract val into: DirectoryProperty

    @get:Inject
    abstract val files: FileSystemOperations

    @TaskAction
    fun copy() {
        val root = into.get().asFile
        root.deleteRecursively()
        // The .d.ts files only type the scripts for the web app's checks.
        files.copy { from(reader); into(root.resolve("ReaderWeb")); exclude("**/*.d.ts") }
        files.copy { from(foliate); into(root.resolve("foliate")); exclude("**/*.md") }
        files.copy { from(fonts); into(root.resolve("fonts")) }
        // Each font's license, for the Acknowledgements screen; foliate's
        // and its vendored libraries' are read where they're copied above.
        for ((folder, license) in readerFontLicenses(fonts.files)) {
            folder.resolve("OFL.txt").copyTo(root.resolve(license), overwrite = true)
        }
    }

    companion object {
        /**
         * Each of the reader's font folders in fonts, with where its license
         * goes in the assets, as licenses/fonts/<Font>-OFL.txt (core's
         * Acknowledgements.FONTS), the font named from its files
         * ("NotoSerif-Variable.ttf" is NotoSerif).
         */
        fun readerFontLicenses(fonts: Iterable<File>): Map<File, String> =
            fonts.flatMap { it.listFiles().orEmpty().filter(File::isDirectory) }.sortedBy { it.name }.mapNotNull { folder ->
                val face = folder.listFiles().orEmpty().map { it.name }.firstOrNull { it.endsWith(".woff2") || it.endsWith(".ttf") }
                face?.let { folder to "licenses/fonts/${it.substringBefore('-')}-OFL.txt" }
            }.toMap()
    }
}

androidComponents {
    onVariants { variant ->
        // Every file copied below from outside mobile/android, the brand's
        // and the reader's, also goes in the paths scripts/upload-changes.sh
        // counts as the app's, or changing it uploads no build to Google
        // Play.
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

        // The web reader's fonts, and Android's own: Tinos, the serif the
        // page draws Times and an unstyled book in (core's StandardFont),
        // as googlefonts/tinos ships it in fonts/webfonts (v1.340, commit
        // 3b4482a, the files Google Fonts serves), with its OFL.txt.
        val readerFonts = listOf(layout.projectDirectory.dir("../../../app/assets/fonts"), layout.projectDirectory.dir("fonts")).map { it.asFile }
        val copyReader = tasks.register<CopyReaderAssets>("copy${variant.name.replaceFirstChar(Char::uppercase)}ReaderAssets") {
            reader.set(layout.projectDirectory.dir("../../ios/Shisho/Reader/ReaderWeb"))
            foliate.set(layout.projectDirectory.dir("../../../app/libraries/foliate"))
            fonts.from(readerFonts)
        }
        variant.sources.assets?.addGeneratedSourceDirectory(copyReader, CopyReaderAssets::into)

        // The release build's resource shrinking can rename files, so the
        // debug APK, with the same files under their own names, is checked.
        if (variant.buildType == "debug") {
            fun libraryFiles(type: String) = variant.runtimeConfiguration.incoming.artifactView {
                attributes { attribute(Attribute.of("artifactType", String::class.java), type) }
                componentFilter { it is ModuleComponentIdentifier }
            }.files
            val checkAcknowledged = tasks.register<CheckAcknowledged>("checkAcknowledged") {
                apk.set(variant.artifacts.get(SingleArtifact.APK))
                libraryJni.from(libraryFiles("android-jni"))
                libraryAssets.from(libraryFiles("android-assets"))
                libraryRes.from(libraryFiles("android-res"))
                // What the app ships beyond the libraries the AboutLibraries
                // plugin records, each with its entry in core's
                // Acknowledgements: FFmpeg's ALAC decoder with Media3's glue
                // for it, the fonts copied from the iOS app above, and the
                // reader's foliate-js, the libraries vendored into it, and
                // its fonts. Each folder is claimed without its subfolders,
                // so a library vendored into one later needs a claim and an
                // entry (Acknowledgements.reader) of its own.
                claimed.addAll(listOf("libavcodec", "libavutil", "libswresample", "libffmpegJNI").map { "lib/*/$it.so" })
                // SQLite's uint collation (../uint), which is public domain,
                // so it has no license to pass on and no entry.
                claimed.add("lib/*/libsqliteuint.so")
                claimed.addAll(files.values.filter { it.startsWith("font/") }.map { "res/$it" })
                claimed.addAll("assets/foliate/*", "assets/foliate/ui/*", "assets/foliate/vendor/fflate.*", "assets/foliate/vendor/zip.js*")
                val fontLicenses = CopyReaderAssets.readerFontLicenses(readerFonts)
                claimed.addAll(fontLicenses.keys.map { "assets/fonts/${it.name}/*" })
                // The reader's page is the app's own, copied from the iOS app.
                claimed.add("assets/ReaderWeb/*")
                claimedLicenses.addAll("assets/licenses/ffmpeg/NOTICE", "assets/licenses/ffmpeg/COPYING.LGPLv2.1")
                claimedLicenses.addAll(licenses.values.map { "assets/$it" })
                claimedLicenses.addAll(
                    "assets/foliate/LICENSE", "assets/foliate/vendor/fflate.LICENSE", "assets/foliate/vendor/zip.js.LICENSE",
                    "assets/foliate/vendor/zip.js.sjcl.LICENSE",
                )
                claimedLicenses.addAll(fontLicenses.values.map { "assets/$it" })
            }
            tasks.matching { it.name == "assemble${variant.name.replaceFirstChar(Char::uppercase)}" }.configureEach { dependsOn(checkAcknowledged) }
        }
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
    implementation(libs.webkit)
    implementation(libs.work.runtime)
}
