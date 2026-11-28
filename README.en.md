# Phone Page Remote

[简体中文](README.md) · [Project site](https://mindydora8023-prog.github.io/phone-page-remote/?lang=en)

Use a Windows keyboard to turn pages, browse short videos, scroll through articles, and control Android navigation over Bluetooth Low Energy. You can remap both keys and enable global shortcuts. Both apps work offline.

## What's new in v1.7.0

- In **Media and volume** mode, F9 lowers media volume and F10 raises it. In **Custom mapping**, assign each key independently to a horizontal swipe, vertical swipe, slow scroll, Back, Home, volume change, or play/pause. Windows saves both the shortcuts and their actions.
- The scan list shows each receiver's Bluetooth advertisement signal. When connected, Windows shows the latest advertisement signal and refreshes the phone's battery level and charging state. Missing readings appear as `--`.
- Expand **Connection diagnostics** to view, copy, or clear the last 100 scan, pairing, connection, reconnect, and command events. Windows keeps the log in memory.
- The existing gestures, system shortcuts, and pairing work with mixed v1.6.0 and v1.7.0 installations. Media actions and battery readings require the v1.7.0 Android receiver.

## What's new in v1.6.0

| Windows mode | Default F9 | Default F10 |
| --- | --- | --- |
| Slow reading | Slow downward swipe to scroll up | Slow upward swipe to scroll down |
| System shortcuts | Go back | Return to the Android home screen |

Keep your phone on and unlocked. Both modes use the existing accessibility service and require v1.6.0 or later on both devices. All four original swipe modes work with mixed versions.

## What's new in v1.5.0

- Windows detects unexpected disconnects even while idle. Auto-reconnect is on by default and makes up to five attempts, with waits of 1, 2, 4, 8, and 16 seconds. The app shows the current attempt and the outcome. Cancel the retry, scan again, or turn auto-reconnect off to stop it.
- Enable **Minimize to system tray** to move the window to the Windows notification area when you minimize it. Left-click the tray icon to restore the window. Right-click to show the window, toggle global shortcuts, or quit. If Windows cannot locate the tray icon, the app stays on the taskbar. Both settings are saved across restarts.
- GitHub Actions builds and tests both apps. Pushing a `v*` tag publishes the Windows EXE, the Android APK, and `SHA256SUMS.txt`.

## Install and use

Download both apps from [GitHub Releases](https://github.com/mindydora8023-prog/phone-page-remote/releases). If you download a Windows ZIP, extract it before opening the EXE.

1. Open `PhonePageRemote.exe` on x64 Windows 10 version 2004 or later, or Windows 11. The computer needs Bluetooth and the Microsoft Edge WebView2 Runtime. The EXE is distributed without Authenticode signing.
2. Install `PhonePageReceiver-Android.apk` on an Android 8.0 or later device that supports BLE advertising. Open the receiver app, grant the requested permissions, enable its accessibility service, and start Bluetooth reception. If Android blocks accessibility access under **Restricted settings**, allow restricted settings from the app's system info screen and try again.
3. In the Windows app, scan for phones, select your receiver, and either pair or enter the 32-character code displayed on your phone. For pairing, check that the six digits match on both devices and tap **Allow** on the phone. Windows remembers the pairing key for later connections.
4. Keep your phone on and unlocked, select a control mode on Windows, and press `F9`, `F10`, or the on-screen buttons. If reading or video swipes go the wrong way, choose the corresponding reversed mode.
5. Use **Remap** to change either shortcut. The app supports arrow keys, Page Up, Page Down, Home, End, and F1–F24 except F12, as well as common keys with Ctrl, Alt, Shift, or Win. Enable global shortcuts after connecting to use them from another app or while minimized. `Ctrl+Shift+F7` and `Ctrl+Shift+F8` worked in the background during testing. Global shortcuts start off each time you launch the app.

Windows stores preferences in `%APPDATA%\PhonePageRemote\settings.json`. It encrypts remembered pairing keys with DPAPI for the current Windows user and stores the encrypted value as Base64. When loading plaintext keys from v1.1.0 or earlier, the app attempts to rewrite them in the encrypted format. Use **Forget key** to clear the stored key. Normal connections and page commands use HMAC authentication. During pairing, Windows sends a newly generated key to the phone over BLE for approval.

If the phone changes its key and Windows reports that authentication failed, check the code on the phone and enter it again. Scan again if the phone's Bluetooth address has changed. You can stop the receiver from its persistent notification. A GATT acknowledgment means the phone accepted the command. The foreground app still determines whether the swipe turns a page.

## Build from source

- On Windows, run `./windows/build.ps1` in PowerShell. It uses the Go installation under `.toolchain/go` when available and otherwise uses Go 1.27.3 or later from PATH. The script uses the MyGO v0.1.3 compiler to generate the gesture mapping, runs `go test -timeout 30s ./...` and `go vet ./...`, and writes the EXE to `dist/`. The desktop app uses MyGo, WebView2, and WinRT BLE.
- Run `./android/build.ps1` with JDK 11 or later, Android SDK Platform 36, and Build Tools 36.0.0. The script runs the three JVM test suites and uses AAPT2, javac, D8, zipalign, and apksigner to build and verify the debug APK. See the [Android build notes in Chinese](android/README.md).
- From the repository root, run `powershell -ExecutionPolicy Bypass -File .\scripts\release-check.ps1` to build and test both apps, check version consistency, and verify the release APK's signature and alignment. The script writes the EXE, APK, and `SHA256SUMS.txt` to `dist/`.
- CI runs the same scripts and uploads the EXE and APK as artifacts. Before publishing a tag, configure the repository Actions secret `ANDROID_DEBUG_KEYSTORE_BASE64` with the Base64-encoded `page-remote-debug.p12` used for previous releases. The release workflow checks the resulting signing certificate against v1.4.0 so existing installations can upgrade. Regular CI builds use a temporary debug key.

## GitHub Pages

The project site covers features, setup, and downloads in English and Simplified Chinese. Open [`docs/index.html`](docs/index.html) in a browser for a local preview. To publish it, select the default branch and `/docs` folder in the repository’s GitHub Pages settings.

## Interface

Both apps use a Swiss grid, Klein blue, square controls, and a square status indicator. The Windows design tokens live in the `:root` block of `windows/ui/style.css`. Android colors and spacing live in `res/values/colors.xml` and `dimens.xml`, with dark colors in `res/values-night/colors.xml`. Both apps follow the system theme. Windows also follows the reduced-motion preference.

## v1.7.0 real-device verification

On November 28, 2026, we tested live BLE between Windows 11 x64 and an Android 17 handset (`2608BPX34C`). `adb install -r` upgraded v1.0.0 to v1.7.0 in place and installed the rebuilt v1.7.0 APK over it. Android preserved the original install timestamp. The phone was awake and unlocked, Bluetooth and the accessibility service were enabled, and the receiver ran as a foreground service. We checked the setup layout on the unfolded display. `AndroidRuntime` logged no crashes during installation or testing.

- Windows discovered one device advertising the receiver's service UUID at −56 dBm (good). HMAC authentication accepted the active key and rejected an incorrect key.
- BLE and `dumpsys battery` both reported 43% and charging over USB. Each battery read required fresh HMAC authorization. The receiver rejected a repeat read on the same link and a fresh read without authorization after the Windows app disconnected.
- `volume_up` raised the speaker's `STREAM_MUSIC` index from 25 to 35. `volume_down` returned it to 25. An Android media session received both `KEYCODE_MEDIA_PLAY_PAUSE` events from `media_toggle`, with no `SecurityException` in the test logs. The Windows Go client measured GATT acknowledgments of 120, 120, and 108 ms, respectively.
- Foreground key events in the packaged EXE triggered `media_toggle` with `Ctrl+Alt+A` and `volume_up` with `Ctrl+Alt+B`. Both shortcuts and action assignments survived an EXE restart. The legacy reading-mode `next` action received a GATT acknowledgment (122 ms), and the Android touch probe recorded a left swipe.
- Windows reconnected automatically and resumed battery reads after the receiver restarted. Recovery took about 5.1 seconds. Manual disconnect, rescan, and reconnect with the remembered key also passed. The diagnostic ring buffer recorded scanning, connection, battery readings, GATT acknowledgment latency, disconnection, and recovery. None of the 37 live entries inspected exposed credentials.

This run covered USB charging, the unlocked screen, and foreground shortcuts. It did not cover an unplugged phone, the lock screen, background global shortcuts, mixed v1.6.0 and v1.7.0 installations, or third-party content apps.

## Prior device testing

Windows x64 testing covered remapping, gesture mode changes, preference persistence, empty scan results, and normal exit. An Android 17 device was used to verify BLE discovery, rejection of an incorrect key, pairing with the correct key, and all four swipe directions. The modified shortcuts worked while Notepad had focus, and the default F9 and F10 keys worked in the foreground. The swipe tests used a touch-event test page.
