# LANBridge

Share files and clipboard text between your Windows PC and Android phone. Pair with a QR code on the same Wi-Fi network or hotspot. When Wi-Fi is unavailable, you can send files directly from Windows to Android over Bluetooth.

[GitHub Releases](../../releases) · [Connect your devices](#connect-your-devices) · [Build from source](#build-from-source)

## Preview 5

- Follow Wi-Fi transfers in both directions with live progress, speed and estimated time remaining.
- Keep transfers running in the Windows tray or in the Android background. Clear finished items in the Android Queue without removing files.
- Switch desktops or disconnect from the device menu on Android. Uploads appear as sent, so the phone only offers to save new files shared by the PC.

## Windows and Android

![LANBridge on Windows showing devices, clipboard, file transfers, and activity](website/pc-light.png)

<table>
  <tr>
    <th>Android Bridge</th>
    <th>Android dark theme</th>
  </tr>
  <tr>
    <td><img src="website/phone-light.png" alt="LANBridge on Android with clipboard controls and Bridge, Queue, and History tabs" width="280"></td>
    <td><img src="website/phone-dark.png" alt="Android clipboard and nearby sharing controls in the dark theme" width="280"></td>
  </tr>
</table>

- **Windows** has one workspace for paired devices, clipboard sync, drag-and-drop file sharing, and recent activity.
- **Android** has a clipboard editor and file picker in **Bridge**, background transfers in **Queue**, and searchable shared items in **History**.
- **Bluetooth reception** shows the file name and progress, lets you choose where to save, and lets you receive another file from the same screen.

## Connect your devices

### Wi-Fi or hotspot

1. Extract the Windows ZIP. Keep the manifest beside `LANBridge.exe` and open the app.
2. Connect both devices to the same trusted network. On Windows, select **Pair phone via QR** and turn on sharing when prompted.
3. On Android, tap **Pair a desktop**, then **Scan desktop QR code**. You can also paste the invitation link.
4. To send a file, use **Transfers** on Windows or **Send files** on Android. To send text from Android, use **Send to PC**. With clipboard sync active, copied Windows text appears in the Android app.

### Bluetooth without Wi-Fi

1. Pair the Windows PC and Android phone in their Bluetooth settings.
2. On Android, open **Bridge → Receive via Bluetooth**.
3. On Windows, select **Transfers → Bluetooth files**, choose the phone, and pick a file.
4. Choose where to save the file on Android.

Direct Bluetooth currently supports **files up to 100 MiB from Windows or Android to another Android device**. Use Wi-Fi for Android-to-Windows transfers and clipboard sync.

## Build from source

| App | Requirements | Build |
| --- | --- | --- |
| Windows x64 | Go 1.27.5 or newer and Microsoft Edge WebView2 | Run `./apps/windows/build.ps1` from PowerShell. The ZIP appears in `dist/`. |
| Android 8+ | JDK 21 and Android SDK 36 | Run `gradlew.bat :app:assembleDebug` from `apps/android`. The debug APK appears in the app's Gradle build output. |

To prepare the local [website](website/), copy the Android debug build to `dist/LANBridge-Android.apk` alongside `dist/LANBridge-Windows.zip`, then run `./scripts/prepare-downloads.ps1`. The script checks both archives and copies them and their SHA-256 checksums into the ignored `website/downloads/` directory. Open `website/index.html` to preview the site with those packages. The app screenshots use sample data.

Version tags run the Go tests, build and check both packages, and create a draft GitHub Release with SHA-256 checksums.

## Secure pairing

Update both apps together. Scan the QR directly from the trusted Windows desktop. The invitation includes a one-time token and the SHA-256 fingerprint of the temporary HTTPS certificate. Keep the whole link private. Android verifies the certificate for pairing, live updates and file transfers. Pair again after restarting sharing or changing network addresses. Legacy HTTP invitations are unsupported.

Use the Android app for QR verification. Ordinary browsers do not verify the QR fingerprint automatically. Never bypass browser certificate warnings. Bluetooth is a separate transport. See [Privacy](website/index.html#privacy).

## Project

[Requirements](docs/design/requirements.md.docx) · [Architecture](docs/design/architecture.md.docx) · [Design](docs/design/design.md.docx) · [Roadmap](docs/design/tasks.md.docx) · [All rights reserved](LICENSE)

## Remote Bridge · clipboard preview

Nearby sharing stays account-free. Use Wi-Fi, QR pairing or Bluetooth as before. For text between networks, open **Remote Bridge** on both devices, sign into the same account and confirm the new device. Pick a destination, type or paste text and select **Send text**. Open Remote Bridge on the recipient to preview, copy or dismiss it. There is no automatic upload of clipboard history.

Each device can receive one encrypted clip of up to 16 KiB. A new clip replaces the previous one. Unread clips expire after ten minutes. Files and images stay on the existing local paths.

The [local development setup](accounts/LOCAL.md) uses a private HTTPS relay on your PC. Android uses ADB port forwarding during development. Cross-network use requires both builds to point to the same reachable HTTPS service. No hosted service is included.

[Google sign-in setup](accounts/LOCAL.md#5-optional-google-sign-in) is available for local web, Windows and Android debug builds. To keep an existing account, sign in with your password first, then use **Security & privacy → Link Google account**.
