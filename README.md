# LANBridge

Share files and clipboard text between your Windows PC and Android phone. Pair with a QR code on the same Wi-Fi network or hotspot. When Wi-Fi is unavailable, you can send files directly from Windows to Android over Bluetooth.

[GitHub Releases](../../releases) · [Connect your devices](#connect-your-devices) · [Build from source](#build-from-source)

## Windows and Android

![LANBridge on Windows showing devices, clipboard, file transfers, and activity](docs/screenshots/windows.png)

<table>
  <tr>
    <th>Android Bridge</th>
    <th>Receive via Bluetooth</th>
  </tr>
  <tr>
    <td><img src="docs/screenshots/android.png" alt="LANBridge on Android with clipboard controls and Bridge, Queue, and History tabs" width="280"></td>
    <td><img src="docs/screenshots/android-bluetooth.png" alt="Android Bluetooth receive screen waiting for a file from a paired Windows PC" width="280"></td>
  </tr>
</table>

- **Windows** has one workspace for paired devices, clipboard sync, drag-and-drop file sharing, and recent activity.
- **Android** has a clipboard editor and file picker in **Bridge**, upload progress in **Queue**, and searchable shared items in **History**.
- **Bluetooth reception** shows the file name and progress, lets you choose where to save, and lets you receive another file from the same screen.

## Connect your devices

### Wi-Fi or hotspot

1. Extract the Windows ZIP. Keep the manifest beside `LANBridge.exe` and open the app.
2. Connect both devices to the same trusted network. On Windows, select **Pair phone via QR** and turn on sharing when prompted.
3. On Android, tap **Pair a desktop**, then **Scan desktop QR code**. You can also paste the invitation link.
4. To send a file, use **Transfers** on Windows or **Send Files** on Android. To send text from Android, use **Push to PC**. With clipboard sync active, copied Windows text appears in the Android app.

### Bluetooth without Wi-Fi

1. Pair the Windows PC and Android phone in their Bluetooth settings.
2. On Android, open **Bridge → Receive via Bluetooth**.
3. On Windows, select **Transfers → Bluetooth files**, choose the phone, and pick a file.
4. Choose where to save the file on Android.

Direct Bluetooth currently supports **Windows-to-Android files up to 100 MiB**. Use Wi-Fi for Android-to-Windows transfers and clipboard sync.

## Build from source

| App | Requirements | Build |
| --- | --- | --- |
| Windows x64 | Go and Microsoft Edge WebView2 | Run `./apps/windows/build.ps1` from PowerShell. The ZIP appears in `dist/`. |
| Android 8+ | JDK 21 and Android SDK 36 | Run `gradlew.bat :app:assembleDebug` from `apps/android`. The debug APK appears in the app's Gradle build output. |

Version tags run the Go tests, build and check both packages, and create a draft GitHub Release with SHA-256 checksums.

## Project

[Requirements](docs/design/requirements.md.docx) · [Architecture](docs/design/architecture.md.docx) · [Design](docs/design/design.md.docx) · [Roadmap](docs/design/tasks.md.docx) · [MIT license](LICENSE)
