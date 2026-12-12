# MusicDL Android（Kotlin + WebView + Go）

从 Android Studio 打开 `desktop_app/kotlin`，或进入该目录运行 Gradle Wrapper。仓库根目录的 `package_app.bat` 和 Android Release 工作流均使用本工程。

## 构建

本机验证环境：JDK 21、Go 1.27.3、Android SDK Platform 35、Build Tools 36.0.0、NDK 28.2.13676358。要求 `go`、`git` 在 PATH 中，设置 `JAVA_HOME`、`ANDROID_HOME`（或配置本地 `local.properties`）。

```powershell
.\gradlew.bat assembleDebug testDebugUnitTest lintDebug
go test -count=1 ./backend
# 可选：使用项目自带 APlayer 和模拟的原生消息端口运行网页桥接回归测试
npm.cmd install --prefix build/web-test --ignore-scripts --no-audit --no-fund jsdom@26.1.0
node --test src/test/player.test.cjs
```

- 默认生成 `build/outputs/apk/debug/MusicDL-debug.apk`，支持 ARM64、Android 8.0+。模拟器构建用 `-Pabi=x86_64`。使用 `-Pabi=all` 同时构建四种 ABI 的分包和通用包。切换 ABI 时会替换同一构建类型的输出。
- Debug ID 为 `com.musicdl.app.util.debug`，与原版分开存储。Release ID 为 `com.musicdl.app.util`，直接运行 `assembleRelease` 得到未签名包；在仓库根目录配置 `ANDROID_KEYSTORE_FILE` 和 `ANDROID_KEYSTORE_PASSWORD` 后执行 `package_app.bat release` 进行签名。默认版本号取 Git 提交数，可用 `-PbuildNumber=数字` 覆盖。
- Gradle 交叉编译 `backend` 为 `libmusicdl.so`，再从本项目 v1.1.9 对应架构的发布包提取 FFmpeg、FFprobe 和 libc++，提取前验证整包 SHA-256。网络受限时可将对应原始 APK 放到 `build/ffmpeg/arm64-v8a.apk`、`build/ffmpeg/x86_64.apk` 或 `build/ffmpeg/all.apk`（通用包）。`clean` 会清理该缓存。
- 精简版加 `-PwithFFmpeg=false`；需要在精简版内提供补装入口时，再传 `-PfullApkUrl=https://你的域名/完整版.apk`（实际使用 ASCII HTTPS 直链）。由系统下载管理器下载，用户确认安装。请确保两版包名、签名相同且完整版版本号不低于精简版。不在可写数据目录执行下载的二进制文件。

## 启动与下载

`Backend.kt` 在单独的工作线程上调用 JNI。Go 先将当前工作目录设为 `filesDir`，配置 `MUSIC_DL_CONFIG_DB=<filesDir>/settings.db`、`MUSIC_DL_COOKIE_FILE=<filesDir>/cookies.json` 和缓存目录，再调用 `appshell.StartDesktopServerAndWait`。Cookie 的实际持久化沿用现有 Go 逻辑，未必单独生成 JSON 文件。

默认打开 `http://127.0.0.1:37777/music/`；端口已占用时换用空闲端口。Activity 重建复用进程内 Go 服务，进程终止时服务也终止。

- **保存到本地目录**：使用 Go 下载队列。默认 `data/downloads` 位于应用私有空间；卸载会删除。无需开通共享存储权限。
- **浏览器下载**：暂存到应用缓存后，使用系统“另存为”选择器导出，不需要所有文件权限。
- **共享目录**：在 Web 设置 → 下载 → Android 存储权限与 FFmpeg 中按需授权，再将本地下载目录改为 `/sdcard/Music` 并保存。Android 11+ 使用特殊的所有文件访问权限，仅供确实需要直接访问共享路径的用户使用。此模式适用于侧载，商店发行前需复核权限策略。
- 打开同一设置页时，Go 在后台分别执行 `ffmpeg -version` 与 `ffprobe -version`。上游 ARM64 工具的 ELF LOAD 对齐为 4 KiB，16 KiB 页设备需实机确认；Go 库使用 16 KiB 对齐。

## 原生播放与后台策略

- `PlaybackService` 使用 Media3 ExoPlayer、MediaSession 和 `mediaPlayback` 类型前台服务。播放队列、进度、循环、随机、倍速与音量由服务管理。音频通过本机 Go 的 `/music/download?…&stream=1` 播放。音频焦点、耳机断开暂停、播放期间的唤醒锁和媒体通知交给 Media3 管理。
- 通知栏、锁屏和蓝牙耳机使用同一媒体会话；可播放、暂停、切换曲目，支持时可拖动进度。点击通知返回页面。无需扫描蓝牙设备或申请悬浮窗权限。
- 在网页设置里开启 **锁屏 / 蓝牙歌词** 并保存（默认关闭，沿用原蓝牙歌词选项）。服务独立读取本地 Go 的行级 LRC，按播放位置更新系统媒体标题。关闭网页悬浮歌词不影响锁屏歌词。无歌词时保留曲名。锁屏展示样式、刷新频率与可见性取决于系统和设备。
- `PlayerBridge` 仅接收当前本地服务源主框架的消息。`native-player.js` 将 APlayer 用作界面，避免双重播放。仅页面可见时周期同步进度，重新进入时优先采用服务内的队列。需要支持文档起始脚本与 WebMessageListener 的 Android System WebView，否则提示升级并回退到网页播放。
- 正在播放时退到后台或划掉任务，播放不依赖 Activity 或网页定时器。暂停后由 Media3 管理前台状态；清空队列停止播放。此策略不是全天保活，不保障纯下载任务常驻，也不在强制停止或系统杀进程后偷偷重启。进程重启使用原网页保存的播放清单，需手动继续播放。

## 真机验收

1. 首次安装后不授予存储权限，确认首页自动加载、刷新及旋转不重复启动后端。
2. 在下载设置里查看两项工具检测结果；测试下载、歌词和封面嵌入。
3. 测试浏览器下载的取消与导出；验证拒绝共享权限不影响私有目录和文件选择器。
4. 重启后检查设置持久化；授权后再测试 `/sdcard/Music` 读写。
5. 选三首歌，测试播放、拖动、倍速、循环和随机；锁屏后用耳机及系统卡片暂停、继续、上下曲，验证断开耳机时暂停。
6. 开关锁屏歌词，测试无歌词曲目、切歌、快进及关闭浮动歌词后的显示。播放中划掉任务，等待自动切歌，点媒体通知返回，对比曲目和进度，确认没有重复播放。
7. 清空队列，检查播放停止。可通过 `adb shell dumpsys media_session` 和 `adb shell dumpsys activity services com.musicdl.app.util.debug` 检查会话和前台状态。
