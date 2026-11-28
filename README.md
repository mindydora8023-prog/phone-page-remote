# 手机翻页器

[English](README.en.md) · [项目展示页](https://mindydora8023-prog.github.io/phone-page-remote/)

用 Windows 键盘通过低功耗蓝牙控制安卓手机。支持小说横滑、短视频竖滑、慢速阅读和系统快捷操作。两枚快捷键均可自定义，也可设为全局快捷键。两端运行时无需网络。

## v1.6.0 新功能

| Windows 控制模式 | 默认 F9 | 默认 F10 |
| --- | --- | --- |
| 慢速阅读 · 长滑 | 手指缓慢下滑，向上滚动 | 手指缓慢上滑，向下滚动 |
| 系统快捷操作 · 返回 / 主屏 | 返回上一级 | 回到安卓主屏 |

手机亮屏并解锁后即可使用，沿用已有的无障碍服务权限。新模式需要两端更新至 v1.6.0 或以上。混用新旧版本时，仍可使用原有四种翻页手势。

## v1.5.0 新功能

- Windows 默认开启「断线时自动重连」。即使没有按键，程序也会检测意外断开，然后分别等待 1、2、4、8、16 秒发起最多 5 次重连。界面会显示当前次数和结果，点「取消重连」「重新扫描」或关闭该设置即可停止。重连多次失败时，可重新扫描并手动连接。
- 开启「最小化到系统托盘」后，点击窗口的最小化按钮会把窗口收进通知区域。左键点托盘图标可恢复窗口，右键菜单可显示窗口、切换全局快捷键或退出。Windows 无法定位托盘图标时，仍可从任务栏恢复窗口。重连和托盘选项都会在重启后保留。
- GitHub Actions 会验证并构建两端。推送 `v*` 标签后，发布流程会上传 Windows EXE、Android APK 和 `SHA256SUMS.txt`。

## 安装与使用

从 [GitHub Releases](https://github.com/mindydora8023-prog/phone-page-remote/releases) 下载 Windows 程序和安卓接收端。如果下载的是 Windows ZIP，先解压，再双击程序。

1. 在 Windows 10 2004 或更新版本、Windows 11 的 x64 电脑上打开 `PhonePageRemote.exe`。需要开启蓝牙并装有 Microsoft Edge WebView2 Runtime。本版 Windows 程序未做 Authenticode 签名。
2. 在支持 BLE 广播的安卓 8.0 或更新版本上安装 `PhonePageReceiver-Android.apk`。打开「手机翻页遥控」，按页面提示授权并开启该应用的无障碍服务，再点「启动蓝牙接收」。如果系统对侧载应用显示「受限设置」，可在应用信息中允许受限设置后返回无障碍界面。
3. 在 Windows 点「扫描手机」，选择列表中的接收端，然后二选一：

   - **免密配对**（推荐）：点「免密配对」，电脑会显示一个 6 位数字，手机同时弹出通知显示同一个数字。两边一致就点「允许」，电脑随即自动连接。之后每次连接都不再需要任何输入。
   - **手动输入**：把手机页面上的 32 位配对密钥填进「手机连接码」再点「连接」。输入一次后同样会被记住。

   手机端「更换密钥」或重新配对后，旧密钥可能失效。如果 Windows 提示密钥被拒绝，请在手机上核对密钥后重新输入。手机重启蓝牙或接收服务后，可重新扫描刷新蓝牙地址。
4. 保持手机亮屏并解锁，在 Windows 端选择控制模式，再按 `F9`、`F10` 或点大按键试发。小说或短视频的滑动方向相反时，选择对应的反向模式。
5. 点「改键」，按下新的按键或组合键。支持方向键、Page Up、Page Down、Home、End、F1–F24（F12 除外），以及由 Ctrl、Alt、Shift、Win 修饰的常用键，部分组合键可能由 Windows 或其他应用占用。要在 Windows 切到其他应用后继续工作，在连接手机后启用全局快捷键。若默认单键在后台没有反应，可试用实测通过的 `Ctrl+Shift+F7` 上一页和 `Ctrl+Shift+F8` 下一页。每次启动默认关闭全局快捷键。

Windows 把按键、手势模式等设置写入 `%APPDATA%\PhonePageRemote\settings.json`。记住的配对密钥经当前 Windows 用户的 DPAPI 加密，再以 Base64 格式保存在同一文件里。加载 v1.1.0 及更早版本的明文密钥时，程序会尝试迁移为加密格式。点「忘记密钥」可清除已保存的密钥。日常连接和翻页通过 HMAC 验证，免密配对时则由电脑通过 BLE 把新生成的密钥交给手机确认。

手机端可从常驻通知停止接收。目前接收端支持安卓。收到 GATT 确认时，Windows 会提示手机已接收指令，实际翻页仍由目标应用处理。

在 Windows 可右键 `PhonePageRemote.exe`，选择「显示更多选项 → 发送到 → 桌面快捷方式」。从源码目录也可运行 `./windows/install-shortcut.ps1 -ExePath 'C:\路径\PhonePageRemote.exe'`，它会在当前用户桌面创建「手机翻页器」，并取用程序内置图标。

## 源码与构建

- Windows 窗口采用 [MyGo 框架](https://mygo.egoist.dev/docs/getting-started)，BLE 调用使用 WinRT，手势映射由 [MyGO 语言](https://github.com/mygo-lang/mygo) 编写并生成 Go 代码。
- 在此目录使用 PowerShell 运行 `./windows/build.ps1`。脚本优先使用仓库内的 `.toolchain/go`，否则使用 PATH 上的 Go（最低 1.27.3）。脚本会用 MyGO v0.1.3 生成手势映射，运行 `go test -timeout 30s ./...` 和 `go vet ./...`，并在 `dist/` 下构建 EXE。
- 安卓构建使用 `./android/build.ps1`。平台依赖和验证命令见 [安卓端构建说明](android/README.md)。
- CI 使用两个现有构建脚本，产物可在对应的 Actions 运行中下载。标签发布需要预先将旧版 Release APK 使用的 `page-remote-debug.p12` 进行 Base64 编码，并保存为仓库的 Actions Secret `ANDROID_DEBUG_KEYSTORE_BASE64`。发布流程会校验签名证书与 v1.4.0 一致，确保 Android 可以覆盖安装。普通 CI 使用临时调试密钥。

## GitHub Pages 展示页

展示页汇总功能、三步安装指南与下载入口，支持一键切换中英文。源码在 [`docs/index.html`](docs/index.html)，直接在浏览器打开即可预览。发布时，在仓库的 GitHub Pages 设置中选择默认分支的 `/docs` 作为来源。

## 界面

两端共用一套瑞士网格视觉：6px/dp 克莱因蓝（`#002FA7`）顶条，大号标题下压一道 2px 墨色粗线，右侧用方块加文字表示实时状态；各节用浅蓝细体编号 01、02、03 分隔，节与节之间是 1px 发丝线；控件一律直角，每节只有一个蓝色主操作，次级操作用发丝线边框或下划线文字。Windows 端的上一页/下一页做成两块并排的大按键，下一页整块填满品牌蓝。颜色、字号与间距在两端各有唯一的定义处——Windows 是 `windows/ui/style.css` 顶部的 `:root` 令牌，安卓是 `res/values/colors.xml` 与 `dimens.xml`（夜间为 `values-night/colors.xml`）。改视觉请改令牌，不要在别处写死数值。

两端都跟随系统主题：Windows 走 `prefers-color-scheme`，安卓走 `values-night` 并同步系统栏图标与底色。字号使用相对单位（Windows 的 `clamp()`、安卓的 `sp` 加标题 autosize），系统字体放大到 200% 时标题、按钮与小块会一起变高，不会裁字。Windows 窗口在 510、720、1200 三档宽度下均无横向溢出；安卓在竖屏、横屏（居中的 648dp 阅读宽度）与 200% 字号下均验证通过。`prefers-reduced-motion` 下关闭所有过渡。

## 已验证

Windows x64 成品已在本机验证按键录入、手势模式切换、设置重启恢复、蓝牙扫描完成后的空列表状态及正常关闭。安卓 APK 通过协议测试、APK 对齐和 v2/v3 签名检查。

安卓 17 实机联调验证了 BLE 扫描发现、错误连接码拒绝、正确连接码配对以及四个方向的触摸事件。Windows 翻页器最小化、记事本处于前台时，`Ctrl+Shift+F7` 和 `Ctrl+Shift+F8` 都能触发手机滑动。默认单键 `F9` 和 `F10` 在翻页器前台验证通过，在此次后台测试中未触发。手势使用独立触摸测试页核验，未逐一测试小说和短视频应用。

