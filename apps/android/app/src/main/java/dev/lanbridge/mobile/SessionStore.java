package dev.lanbridge.mobile;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;
import java.io.File;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

// Only accessed on AccountDialog's serial worker. The server checks expiry
// and revocation on every request. Never persist a password or sync phrase.
final class SessionStore {
    private static final String ALIAS = "account-session-v1";

    // Preserve existing local sessions, while binding hosted sessions to their service.
    private static byte[] binding(Context context) {
        String origin = BuildConfig.ACCOUNT_ORIGIN;
        return (context.getPackageName() + (origin.equals("https://localhost:8443") ? "" : "|" + origin))
                .getBytes(StandardCharsets.UTF_8);
    }

    private static AtomicFile file(Context context) {
        return new AtomicFile(new File(context.getNoBackupFilesDir(), ALIAS));
    }

    private static SecretKey key(boolean create) throws Exception {
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        SecretKey key = (SecretKey) store.getKey(ALIAS, null);
        if (key != null || !create) return key;
        KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
        generator.init(new KeyGenParameterSpec.Builder(ALIAS,
                KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());
        return generator.generateKey();
    }

    static boolean valid(String value, String prefix) {
        return value.startsWith(prefix) && value.substring(prefix.length()).matches("[A-Za-z0-9_-]{43}");
    }

    static String load(Context context, String prefix) {
        AtomicFile file = file(context);
        try {
            byte[] data = file.readFully();
            Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(Cipher.DECRYPT_MODE, key(false), new GCMParameterSpec(128, data, 0, 12));
            cipher.updateAAD(binding(context));
            String value = new String(cipher.doFinal(data, 12, data.length - 12), StandardCharsets.US_ASCII);
            if (valid(value, prefix)) return value;
        } catch (Exception ignored) {
            // Missing, corrupt, or invalidated key. Start signed out.
        }
        file.delete();
        return "";
    }

    static void save(Context context, String value) {
        AtomicFile file = file(context);
        if (value.isEmpty()) {
            file.delete();
            return;
        }
        FileOutputStream out = null;
        try {
            Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(Cipher.ENCRYPT_MODE, key(true));
            cipher.updateAAD(binding(context));
            byte[] encrypted = cipher.doFinal(value.getBytes(StandardCharsets.US_ASCII));
            out = file.startWrite();
            out.write(cipher.getIV());
            out.write(encrypted);
            file.finishWrite(out);
        } catch (Exception ignored) {
            if (out != null) file.failWrite(out);
            file.delete();
        }
    }

    private SessionStore() {}
}
