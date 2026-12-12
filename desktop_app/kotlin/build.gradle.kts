import java.net.URI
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
    testImplementation("junit:junit:4.13.2")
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
val fullApk = providers.gradleProperty("fullApkUrl").orNull.orEmpty()
require(fullApk.isEmpty() || fullApk.matches(Regex("https://[a-zA-Z0-9./_~-]+"))) { "Use an HTTPS fullApkUrl" }
val buildNumber = providers.gradleProperty("buildNumber").orElse(providers.exec {
    commandLine("git", "rev-list", "--count", "HEAD")
    isIgnoreExitValue = true
}.standardOutput.asText.map { it.trim().ifEmpty { "1" } }).get().toInt()
val api = 26
val generated = layout.buildDirectory.dir("generated")
val repo = file("../..")

android {
    namespace = "com.musicdl.app"
    compileSdk = 35
    ndkVersion = "28.2.13676358"
    defaultConfig {
        applicationId = "com.musicdl.app.util"
        minSdk = api
        targetSdk = 35
        versionCode = buildNumber
        versionName = "1.0.0.$buildNumber"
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
        res.directories.add(generated.get().dir("icons").asFile.absolutePath)
        jniLibs.directories.add(generated.get().dir("jniLibs").asFile.absolutePath)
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
        val output = generated.get().file("jniLibs/$target/libmusicdl.so").asFile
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
            archive.parentFile.mkdirs()
            val url = URI("https://api.github.com/repos/guohuiyuan/go-music-dl/releases/assets/$asset")
            val connection = url.toURL().openConnection().apply {
                connectTimeout = 15000
                readTimeout = 60000
                setRequestProperty("Accept", "application/octet-stream")
            }
            connection.getInputStream().use { input -> archive.outputStream().use { input.copyTo(it) } }
            check(valid(archive)) { "FFmpeg archive failed SHA-256 verification: $archive" }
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
