# LANBridge · Local accounts

Local preview only. The app still works without a login. Use a private computer and disposable notes or nicknames until device testing is complete. No Google, Firebase, Atlas or cloud configuration is required.

## 1. Start and stop

Use PowerShell 7 on Windows from the repository root. Install Go as specified in accounts/go.mod and MongoDB Community Server under Program Files. Leave any existing MongoDB service alone.

```powershell
.\accounts\local.ps1
```

Open [the account-enabled site](https://localhost:8443/). The launcher builds an HTTPS service on loopback port 8443 and starts its own authenticated MongoDB on loopback port 27843. It generates separate server certificates, database credentials and a restricted database role. It does not modify the system MongoDB instance or the Windows trust store. Registration is open to local clients, including any clients connected through a tunnel you set up. Do not forward these ports to a network.

Stop both local processes with `./accounts/local.ps1 -Stop`. Run the start command again after backend or account asset changes. The database persists across restarts. The launcher is for development, not a Windows startup service. Check the private api.log and mongo.log files if startup fails. Never paste these logs without reviewing them for sensitive data.

## 2. Certificate and data locations

The private state folder is `%LOCALAPPDATA%\LANBRIDGE-Local`. Keep it outside Git and public downloads. The db folder, *.secret, *.pem, live sessions and logs must stay private. Keep the folder protected with OS access controls and disk encryption. This setup does not configure disk encryption or automated backups.

The public **issuer.crt** is the only certificate file needed by clients. The Windows app loads it directly. For the browser, prefer a separate development browser profile with a profile-specific certificate store. Import only this locally generated issuer as a website authority in that profile, after checking its name, source and fingerprint. Do not bypass certificate errors. If your browser only offers system-wide trust, use the native Windows build instead. Remove development trust when done. Never import site.pem or database.pem. Check the certificate fingerprint locally with:

```powershell
$issuer = Join-Path $env:LOCALAPPDATA 'LANBRIDGE-Local\issuer.crt'
$cert = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($issuer)
$cert.Subject
$cert.GetCertHashString('SHA256')
```

Use a dedicated browser profile for local previews. Cookies on localhost can reach other HTTPS ports. Avoid unrelated local web services in that profile. The local issuer signing key is discarded, so certificate renewal requires issuing a new local set and rebuilding clients. Keep the database and its credentials intact.

## 3. Use the account

Select **Remote Bridge** on the website, Windows app or Android Bridge screen. Local transfers and clipboard sync work without an account. Choose **Continue with Google** and confirm a username on your first visit. For a password account, choose **Create account**. Pick a username, a unique password of 15 or more characters and a device label. Save the password in your password manager. There is no reset service yet. Accounts are separate for each product.

Edit the profile to choose a display name and avatar. The app confirms the first sign-in when there is no unexpired confirmed session. Confirmation marks a device in the account list. It is separate from authentication and from pairing for local transfers.

- **One screen shows a code.** On your confirmed device, open your account and enter the six digits in the popup. You can also go to **Signed-in devices** and select **Confirm** beside the matching device.
- **Both screens show codes.** Leave one screen open. On the other, select **Enter the other code** and enter the six digits from the first screen. Verify with the same linked Google account or the account password when prompted. This confirms both devices. Never give a code to someone else.
- **The code expired.** Select **Get a new code** on the device displaying it. Each code lasts ten minutes. After closing a popup, use **Show my code** or **Enter the other code** below your profile.
- **You don’t recognise a device.** Revoke its session. Sign-in alerts appear in the app while the account panel is active. No email or push notification is sent.

The server retains up to six sessions. Confirmed member sessions last up to 30 days. Other sessions last up to 12 hours. Signing out, revoking access or changing the password ends the affected sessions early. Windows saves a protected session under `%LOCALAPPDATA%\LANBRIDGE\Auth\session.dpapi`. Android uses a Keystore key and a private file excluded from backup. Keep both out of source control and releases. The sign-in cache never stores account passwords.

### Devices and sharing

The session list shows recently active and idle sign-ins. Optional nicknames are stored separately, up to 12. Profiles, session labels and nicknames are readable by the database operator. Use non-sensitive names. Local transfers, the local clipboard and QR credentials stay outside the account service. Only text sent with **Send text** uses the encrypted relay. Continue pairing with a local QR code. Revoking a sign-in leaves existing LAN and Bluetooth pairings untouched.

### Test Remote Bridge

1. Open **Remote Bridge** on both clients. Confirm the two sessions. Each confirmed member client registers a public key when the panel opens. Local QR pairing is independent.
2. Choose the recipient, then paste or type a short message. Select **Send text**. The recipient checks for messages while the panel is open. Use the refresh arrow for an immediate check.
3. Preview the text, use **Copy text** if needed, then **Dismiss**. Copying on Windows also updates the system clipboard. Pause local clipboard sync first if you have other nearby devices paired.
4. Close the recipient panel, send a reply and reopen within ten minutes. The latest clip replaces any previous clip for that recipient. Sign out a sender to invalidate its queued clip. Existing copies on a device stay there.

## 4. Build the apps after starting the service

```powershell
.\apps\windows\build.ps1
.\apps\android\gradlew.bat -p apps/android :app:testDebugUnitTest :app:assembleDebug
```

Windows output is `dist/LANBridge-Desktop/LANBridge.exe`. The Android debug APK is `apps/android/app/build/outputs/apk/debug/app-debug.apk`. Only debug builds include the public development issuer. Rebuild after changing the issuer. The default builds point to loopback. No public relay is provisioned.

To build for a separately deployed relay, run the [hosted setup](README.md) with a valid HTTPS certificate. Migrate existing databases before upgrading. Set the same origin without a trailing slash on both clients. Use your own host in place of the example.

```powershell
.\apps\windows\build.ps1 -AccountOrigin 'https://bridge.example.org'
.\apps\android\gradlew.bat -p apps/android '-PaccountOrigin=https://bridge.example.org' :app:assembleDebug
```

The hosted builds use the operating system trust store. Configure the account service and Google redirect URLs for the deployed origin. Keep credentials on the service. Never bundle an OAuth secret in a client.

With one trusted USB debugging device connected, use the Android SDK platform tools. Verify device identity first. Avoid uninstalling an app with real local data. Use an isolated QA install or emulator for tests.

```powershell
$adb = Join-Path $env:LOCALAPPDATA 'Android\Sdk\platform-tools\adb.exe'
& $adb devices
& $adb reverse tcp:8443 tcp:8443
# After testing
& $adb reverse --remove tcp:8443
```

Only forward the HTTPS API port. Never forward MongoDB. The phone can reach this PC's service through the reverse while USB debugging is connected.

## 5. Optional Google sign-in

Choose **Continue with Google**. The first time, choose a username to create a new member account. Already use a password here? Sign in with it first. In **Security & privacy** enter the current password and select **Link Google account**. Google emails and display names are never used to match accounts.

If you signed up through Google, use **Set password with Google** to enable password access. Disconnecting Google requires a local password and revokes all sessions. Password changes also sign out all devices. Google-only accounts confirm deletion by signing in with the same identity again.

### Google Auth Platform

1. In [Clients](https://console.cloud.google.com/auth/clients), select **LANBridge Dev**. Use External, Testing and your test Google account. Request only openid, email and profile.
2. On the **Web application** client, set the authorized JavaScript origin to `https://localhost:8443`. Under **Authorized redirect URIs** add exactly `https://localhost:8443/auth/google/callback` with no trailing slash. Save. The two fields have different purposes. A redirect mismatch means the full callback must be checked against the selected Web client. [Google web server guide](https://developers.google.com/identity/protocols/oauth2/web-server).
3. The Windows client uses **Desktop app** credentials, the system browser and a one-time loopback listener on 127.0.0.1. The desktop app relays the code to its own Go account service. Web and Windows both use PKCE and state. [Native apps](https://developers.google.com/identity/protocols/oauth2/native-app).
4. The Android client uses [Credential Manager](https://developer.android.com/identity/sign-in/credential-manager-siwg) and a server nonce. Register the debug package `dev.lanbridge.mobile` and the SHA-1 for that build. The Android picker requests the Web client ID as its server audience. For release create a separate client for `dev.lanbridge.mobile` with the release signing certificate. Never distribute signing keys.

### Server configuration

For local development only, create `%LOCALAPPDATA%\LANBRIDGE-Local\LANBridge-Google.env` inside the protected directory created by the launcher. Use plain key=value lines. Keep the file out of Git, Android and Windows package assets, screenshots, and chat. Values are read on service startup. Stop the service before changing the file, then start it again. In a hosted deployment use server-side environment variables supplied by a secret manager instead.

```dotenv
LANBRIDGE_GOOGLE_WEB_CLIENT_ID=
LANBRIDGE_GOOGLE_WEB_CLIENT_SECRET=
LANBRIDGE_GOOGLE_ANDROID_CLIENT_ID=
LANBRIDGE_GOOGLE_DESKTOP_CLIENT_ID=
LANBRIDGE_GOOGLE_DESKTOP_CLIENT_SECRET=
```

Use the desktop secret only if issued by Google. With no Google configuration the password and offline flows remain available. Check **/api/google-config** on the local HTTPS origin for the enabled flag. It does not return credentials. No Firebase configuration or service account is needed.

The Go service verifies ID token signatures against Google's keys, checks issuer, audience, authorized presenter, expiry, issue time, verified-email status and the single-use nonce. It stores the verified Google subject under a unique sparse index and can cache a small re-encoded profile image. It does not persist OAuth tokens or email addresses. Identity data and profile pictures are visible to the account database operator. [ID token verification](https://developers.google.com/identity/gsi/web/guides/verify-google-id-token).

The local launcher migrates the account index automatically. Hosted instances must run **go run . migrate-db** with a provisioning identity before deploying, following a tested backup. Pending OAuth attempts live in one server process. Use a single instance for this preview. Do not expose the local MongoDB ports or forward them to a phone.
