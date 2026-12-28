# LANBridge account service · private preview

Start with the [local setup and Google sign-in checklist](LOCAL.md).

Local previews include a themed profile, session management, new sign-in alerts, cross-device confirmation and optional nicknames. Device confirmation does not pair devices for sharing. Files, local clipboard history and LAN pairing keys stay independent.

## Remote clipboard

Only a confirmed member session can register a P-256 public key or send an encrypted clip to another confirmed member session on the same account. The key is fixed for that session. The private key is stored as a non-exportable Web Crypto key in the client's IndexedDB. Losing the local key requires signing out and back in. The relay authenticates the key directory. This preview does not independently verify keys against a malicious service.

- `PUT /api/remote-key` registers the current session's public key. `GET /api/devices` returns eligible peers and the caller's own inbox.
- `POST /api/remote-clip` accepts a destination, recipient key, 12-byte nonce and ciphertext. The client uses ECDH, HKDF-SHA-256 and AES-256-GCM, binding the two session IDs in their sending order. Payloads are limited to 16 KiB of UTF-8 before encryption.
- Each recipient has one slot. A new clip replaces its contents. `DELETE /api/remote-clip` requires the matching clip ID, preventing a late dismissal from deleting a newer message. Access ends after ten minutes or loss of either session's eligibility. Cleanup removes expired envelopes on startup and every minute. Backups may retain encrypted data longer.
- The server sees account and session metadata, public keys, timing and message lengths. Do not log request bodies. Active clients poll while the Remote Bridge panel is open. A successful send confirms relay storage, not delivery or copying.
- The existing MongoDB validator needs the optional session fields `remotekey` and `inbox`. Use the migration below before launching an upgraded hosted instance. Never put a TTL index on an embedded expiry.

For hosted environments, use a dedicated HTTPS hostname with no third-party scripts or unrelated apps. Cookies are scoped to a host across ports. For an existing Phase 1 database, back it up and use **go run . migrate-db** with a provisioning identity before updating the server. For new databases follow the steps below.

## Provision a private environment

1. Run from this accounts directory with the sibling website directory present. Use Go as specified in go.mod. Keep the source tree read-only in deployments. The service serves only listed assets.
2. Use a separate, network-restricted MongoDB deployment or isolated database named **lanbridge**. Enable authentication, trusted TLS, encryption at rest, auditing and encrypted backups. Test restoration into an isolated database. Do not use personal data for testing.
3. Provide configuration through your process secret manager. Avoid command history, repository files, frontend bundles and logs.

| Variable | Purpose |
| --- | --- |
| LANBRIDGE_MONGODB_URI | Authenticated mongodb+srv or mongodb URI. URI-encode credentials. Server verification and majority writes are required. Use a system-trusted certificate chain. |
| LANBRIDGE_ORIGIN | Exact browser origin such as https://lanbridge.example.test:8443 without trailing slash |
| LANBRIDGE_LISTEN | Defaults to 127.0.0.1:8443. Keep the listener private. |
| LANBRIDGE_TLS_CERT and LANBRIDGE_TLS_KEY | Paths outside the repository to the HTTPS certificate chain and private key |
| LANBRIDGE_REGISTRATION | Closed unless set to **open**. Open only during controlled enrollment, then restart closed. |

4. With a temporary provisioning identity restricted to this database, run **go run . init-db** once on a fresh database. It creates the accounts collection, schema validator and session lookup index. Review any existing collection before migration. Never drop user data to retry provisioning.
5. Replace provisioning credentials with a dedicated runtime identity restricted to **lanbridge.accounts**. It needs find, insert, update, remove and listIndexes. It needs no user administration, cross-database, bypassDocumentValidation or DDL privileges. Run **go run .**. Confirm HTTPS and the exact host. No forwarded headers are trusted. A reverse proxy must preserve the host and use verified TLS to the service.
6. Enroll with a unique username and password of at least 15 characters (256 bytes maximum). No email or recovery endpoint exists. Keep registration closed on public networks.

## Authorization and data lifecycle

| Role | Own data | Other access |
| --- | --- | --- |
| member | Read, replace, delete | Default at registration |
| reader | Read | No data writes |
| admin | None | Aggregate account count only |

Every recognized role can manage its own sessions, change its password or erase its entire account after reauthentication. Erasure removes the live document. Apply a retention and deletion policy to database backups too. Role assignment is operator-only. Verify the intended identity independently, perform an audited update to the role and clear sessions in the same operation. Never auto-promote a username or the first signup. Database operators are a separate trust boundary.

The normalized username is the unique primary key. Argon2id uses a random 16-byte salt, 32 MiB, three passes and one lane. Sessions use 32 random bytes in Secure, HttpOnly, SameSite=Strict host cookies. Session records include a token digest, device label, confirmation state and timestamps. Each account retains up to six sessions. Sessions start with a 12-hour limit. When a confirmed member checks their device list, the server sets a fixed expiry 30 days after session creation. Reopening the app does not extend it. Unconfirmed, reader and admin sessions keep the shorter limit. Expiry is checked on access. Never place a TTL index on embedded session expiry because it could delete the whole account. Password changes revoke all sessions. A revision check rejects stale writes and deletes with HTTP 409. Reload before retrying.

Requests use same-origin JSON and a custom header with exact Origin validation on writes. Owner, role and session checks are enforced on the server. Set rate limits at the edge before scaling. Current counters are per process and use the immediate peer address. Use bounded logs without credentials, cookies, data, URLs with query strings or raw database errors. Monitor authentication failures, throttling, role changes and backup failures.

## Verification and remaining release work

Run **go test ./...**, **go vet ./...** and **go mod verify** here. For integration tests set **TEST_MONGO_PORT** only to a disposable, loopback-only unauthenticated mongod port and run **go test -count=1 -v ./...**. Tests create and drop a uniquely named QA database. Without the variable the integration test skips. CI uses a temporary service. Never point tests at a personal or production instance.

Before public rollout, add passkeys or MFA, recovery with verified ownership, compromised-password screening, centrally enforced abuse limits and alerts. Check retention, deployment headers, secret rotation and restore procedures. Test the production TLS chain and both database identities separately. Static hosting only gets the HTML meta policy. Configure HTTP response headers such as frame-ancestors, Permissions-Policy and HSTS on the host itself.

References include [MongoDB deployment controls](https://www.mongodb.com/docs/manual/administration/security-checklist/), [OWASP authorization](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html), [session management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html) and [MDN CSP](https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CSP).
