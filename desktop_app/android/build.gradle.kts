import java.io.IOException
import java.net.URI
import java.nio.file.Files
import java.nio.file.StandardCopyOption.REPLACE_EXISTING
import java.security.MessageDigest
import java.util.zip.ZipFile

plugins {
    id("com.android.application") version "9.1.0"
}

dependencies {
    val media3 = "1.7.1"
    implementation("androidx.media3:media3-exoplayer:$media3")
    implementation("androidx.media3:media3-session:$media3")
    implementation("androidx.webkit:webkit:1.12.1")
}

val abi = providers.gradleProperty("abi").getOrElse("arm64-v8a")
val targets = mapOf(
    "arm64-v8a" to ("arm64" to "aarch64-linux-android"),
    "x86_64" to ("amd64" to "x86_64-linux-android"),
    "armeabi-v7a" to ("arm" to "armv7a-linux-androideabi"),
    "x86" to ("386" to "i686-linux-android")
)
require(abi in setOf("arm64-v8a", "x86_64", "all")) { "Use -Pabi=arm64-v8a, x86_64 or all" }
val abis = if (abi == "all") targets.keys else setOf(abi)
val withFFmpeg = providers.gradleProperty("withFFmpeg").getOrElse("true").toBooleanStrict()
val fullApk = providers.gradleProperty("fullApkUrl").orElse(providers.environmentVariable("FULL_APK_URL")).orNull.orEmpty()
require(fullApk.isEmpty() || fullApk.matches(Regex("https://[a-zA-Z0-9./_~-]+"))) { "Use an HTTPS fullApkUrl" }
val appVersion = providers.environmentVariable("APP_VERSION").getOrElse("1.0.0")
require(appVersion.matches(Regex("[0-9]+([.][0-9]+){0,2}"))) { "Invalid APP_VERSION: $appVersion" }
val gitCount = providers.exec {
    commandLine("git", "rev-list", "--count", "HEAD")
    isIgnoreExitValue = true
}.standardOutput.asText.map { it.trim().ifEmpty { "1" } }
val buildNumber = providers.gradleProperty("buildNumber")
    .orElse(providers.environmentVariable("BUILD_NUMBER")).orElse(gitCount).get().toInt()
require(buildNumber in 1..2100000000) { "Invalid Android buildNumber: $buildNumber" }
val api = 26
val generated = layout.buildDirectory.dir("generated")
val repo = file("../..")

android {
    namespace = "com.musicdl.app"
    compileSdk = 35
    buildToolsVersion = "36.0.0"
    ndkVersion = "28.2.13676358"
    defaultConfig {
        applicationId = "com.musicdl.app.util"
        minSdk = api
        targetSdk = 35
        versionCode = buildNumber
        versionName = "$appVersion.$buildNumber"
        if (abi != "all") ndk { abiFilters += abis }
        buildConfigField("String", "FULL_APK_URL", "\"$fullApk\"")
    }
    if (abi == "all") splits.abi {
        isEnable = true
        reset()
        include(*abis.toTypedArray())
        isUniversalApk = true
    }
    // A developer-signed build should not require uninstalling a production app.
    buildTypes.named("debug") { applicationIdSuffix = ".debug" }
    buildFeatures { buildConfig = true }
    sourceSets["main"].apply {
        assets.directories.add(project.file("../shared").absolutePath)
        res.directories.add(generated.get().dir("icons").asFile.absolutePath)
        jniLibs.directories.add(generated.get().dir("goLibs/$abi").asFile.absolutePath)
        if (withFFmpeg) jniLibs.directories.add(generated.get().dir("ffmpegLibs/$abi").asFile.absolutePath)
    }
    // FFmpeg is launched by os/exec and must be extracted into nativeLibraryDir.
    packaging.jniLibs {
        useLegacyPackaging = true
        keepDebugSymbols += "**/*.so"
    }
}

val host = when {
    System.getProperty("os.name").startsWith("Windows") -> "windows-x86_64"
    System.getProperty("os.name").startsWith("Mac") -> "darwin-x86_64"
    else -> "linux-x86_64"
}
val sdk = androidComponents.sdkComponents.sdkDirectory.get().asFile
val ndk = sdk.resolve("ndk/${android.ndkVersion}")
val suffix = if (host.startsWith("windows")) ".cmd" else ""
val buildBackend = abis.map { target ->
    val (arch, triple) = targets.getValue(target)
    val clang = ndk.resolve("toolchains/llvm/prebuilt/$host/bin/$triple$api-clang$suffix")
    tasks.register<Exec>("buildBackend_$arch") {
        val output = generated.get().file("goLibs/$abi/$target/libmusicdl.so").asFile
        doFirst {
            check(clang.isFile) { "Missing Android NDK compiler: $clang" }
            output.parentFile.mkdirs()
        }
        // Let Go's build cache track transitive imports, embedded Web assets and compiler flags.
        environment("GOWORK", "off")
        environment("GOOS", "android")
        environment("GOARCH", arch)
        if (arch == "arm") environment("GOARM", "7")
        environment("CGO_ENABLED", "1")
        environment("CC", "\"${clang.absolutePath}\"")
        commandLine("go", "build", "-p", "4", "-mod=readonly", "-buildmode=c-shared", "-trimpath",
            "-ldflags=-s -w -extldflags=-Wl,-z,max-page-size=16384", "-o", output, "./backend")
    }
}

val prepareIcon = tasks.register<Sync>("prepareIcon") {
    from(repo.resolve("winres/icon_256x256.png"))
    into(generated.map { it.dir("icons/drawable-nodpi") })
}

// Reuse the project's published Android binaries (v1.1.9). Never import its app code.
val prepareFFmpeg = tasks.register("prepareFFmpeg") {
    val (asset, digest) = when (abi) {
        "arm64-v8a" -> "837996571" to "a4d3f17883997436092d7902bae546c527f6ff2111b225590655ab85ec853de5"
        "x86_64" -> "837996572" to "8cc912efa76c7a9f269d84b3075519845db060e661d9a3b65e24e466cf72cbe2"
        else -> "837996576" to "25f0fbc69a06eee7473b00d8a61afe11b2d9ea13fabb709db23354402a2bac49"
    }
    val archive = layout.buildDirectory.file("ffmpeg/$abi.apk").get().asFile
    val output = generated.get().dir("ffmpegLibs/$abi").asFile
    inputs.property("sha256", digest)
    val offline = gradle.startParameter.isOffline
    outputs.dir(output)
    doLast {
        fun valid(file: File): Boolean {
            if (!file.isFile) return false
            val hash = MessageDigest.getInstance("SHA-256")
            file.inputStream().buffered().use { input ->
                val buffer = ByteArray(65536)
                while (true) {
                    val n = input.read(buffer)
                    if (n < 0) break
                    hash.update(buffer, 0, n)
                }
            }
            return hash.digest().joinToString("") { "%02x".format(it) } == digest
        }
        if (!valid(archive)) {
            check(!offline) { "Missing verified FFmpeg cache: $archive (SHA-256 $digest)" }
            archive.parentFile.mkdirs()
            // Public release downloads do not consume the runner's REST API quota.
            val apk = if (abi == "all") "music-dl.apk" else "music-dl_$abi.apk"
            val release = URI("https://github.com/guohuiyuan/go-music-dl/releases/download/v1.1.9/$apk")
            val apiAsset = URI("https://api.github.com/repos/guohuiyuan/go-music-dl/releases/assets/$asset")
            val part = File.createTempFile("$abi-", ".part", archive.parentFile)
            try {
                for (attempt in 1..3) {
                    try {
                        val url = if (attempt == 2) apiAsset else release
                        val connection = url.toURL().openConnection().apply {
                            connectTimeout = 15000
                            readTimeout = 90000
                            setRequestProperty("Accept", "application/octet-stream")
                        }
                        connection.getInputStream().use { input -> part.outputStream().use { input.copyTo(it) } }
                        if (!valid(part)) throw IOException("FFmpeg SHA-256 mismatch for $abi (expected $digest)")
                        Files.move(part.toPath(), archive.toPath(), REPLACE_EXISTING)
                        break
                    } catch (e: IOException) {
                        if (attempt == 3) throw e
                        logger.warn("FFmpeg download failed ($attempt/3), retrying: ${e.message}")
                        Thread.sleep(2000L * attempt)
                    }
                }
            } finally {
                part.delete()
            }
        }
        ZipFile(archive).use { zip ->
            for (target in abis) {
                val dir = output.resolve(target)
                dir.mkdirs()
                for (name in listOf("libffmpeg.so", "libffprobe.so", "libc++_shared.so")) {
                    val entry = requireNotNull(zip.getEntry("lib/$target/$name"))
                    zip.getInputStream(entry).use { input -> dir.resolve(name).outputStream().use { input.copyTo(it) } }
                }
            }
        }
    }
}

tasks.named("preBuild") {
    dependsOn(buildBackend, prepareIcon)
    if (withFFmpeg) dependsOn(prepareFFmpeg)
}

// The same export path is used by Windows, Unix and Actions. Keep assembleRelease
// unsigned for Android Studio; only an explicit exportReleaseApks signs anything.
val apkSigner = sdk.resolve("build-tools/${android.buildToolsVersion}/lib/apksigner.jar")
val outputDir = repo.resolve(providers.environmentVariable("APK_OUTPUT_DIR").getOrElse("."))
val exports = if (abi == "all") listOf("universal", "arm64-v8a", "x86_64") else listOf(abi)

fun runSigner(vararg args: String) {
    check(apkSigner.isFile) { "Missing Android build tools: $apkSigner" }
    val javaBin = File(System.getProperty("java.home"), "bin/java" + if (host.startsWith("windows")) ".exe" else "")
    val result = ProcessBuilder(javaBin.path, "-jar", apkSigner.path, *args).inheritIO().start().waitFor()
    check(result == 0) { "apksigner ${args.first()} failed (exit $result)" }
}

fun verifyPackage(apk: File, expected: Set<String>) {
    ZipFile(apk).use { zip ->
        val paths = zip.entries().asSequence().map { it.name }.toList()
        val packaged = paths.filter { it.startsWith("lib/") && it.endsWith(".so") }.map { it.split('/')[1] }.toSet()
        check(packaged == expected) { "Unexpected native architectures in ${apk.name}: $packaged, expected $expected" }
        check(paths.none { it.startsWith("assets/ffmpeg/") }) { "Tools must be extracted under lib/<abi>" }
        for (arch in expected) {
            val prefix = "lib/$arch/"
            check((zip.getEntry(prefix + "libmusicdl.so")?.size ?: 0) > 0) { "Missing Go backend for $arch" }
            for (tool in listOf("libffmpeg.so", "libffprobe.so", "libc++_shared.so")) {
                val entry = zip.getEntry(prefix + tool)
                if (withFFmpeg) check(entry != null && entry.size >= 1048576) { "Missing or truncated $prefix$tool" }
                else check(entry == null) { "Unexpected $prefix$tool in lite APK" }
            }
        }
    }
    runSigner("verify", apk.path)
}

for (variant in listOf("Debug", "Release")) {
    val release = variant == "Release"
    val type = variant.lowercase()
    val inputDir = layout.buildDirectory.dir("outputs/apk/$type")
    tasks.register("export${variant}Apks") {
        group = "distribution"
        dependsOn("assemble$variant")
        doLast {
            val signing = mutableListOf<String>()
            if (release) {
                val key = System.getenv("ANDROID_KEYSTORE_FILE")?.takeIf { it.isNotBlank() }?.let { repo.resolve(it) }
                check(key != null && key.isFile && !System.getenv("ANDROID_KEYSTORE_PASSWORD").isNullOrEmpty()) {
                    "Release requires ANDROID_KEYSTORE_FILE and ANDROID_KEYSTORE_PASSWORD"
                }
                signing += listOf("sign", "--ks", key.absolutePath, "--ks-pass", "env:ANDROID_KEYSTORE_PASSWORD")
                System.getenv("ANDROID_KEY_ALIAS")?.takeIf { it.isNotBlank() }?.let { signing += listOf("--ks-key-alias", it) }
                val pass = if (System.getenv("ANDROID_KEY_PASSWORD").isNullOrEmpty()) "ANDROID_KEYSTORE_PASSWORD" else "ANDROID_KEY_PASSWORD"
                signing += listOf("--key-pass", "env:$pass", "--v4-signing-enabled", "false")
            }
            val staged = exports.map { arch ->
                val split = if (abi == "all") "-$arch" else ""
                val suffix = if (release) "release-unsigned" else "debug"
                val input = inputDir.get().file("MusicDL$split-$suffix.apk").asFile
                check(input.isFile) { "Expected Gradle output not found: $input" }
                val label = if (arch == "universal") "" else "_$arch"
                val name = if (withFFmpeg) "music-dl$label.apk" else "music-dl-lite$label.apk"
                val apk = temporaryDir.resolve(name)
                if (release) runSigner(*signing.toTypedArray(), "--out", apk.path, input.path)
                else input.copyTo(apk, overwrite = true)
                verifyPackage(apk, if (arch == "universal") targets.keys else setOf(arch))
                apk
            }
            outputDir.mkdirs()
            for (apk in staged) {
                val destination = outputDir.resolve(apk.name)
                Files.copy(apk.toPath(), destination.toPath(), REPLACE_EXISTING)
                logger.lifecycle("Exported $type v$buildNumber: $destination")
            }
        }
    }
}
