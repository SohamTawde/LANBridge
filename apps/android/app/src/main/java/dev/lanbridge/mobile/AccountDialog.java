package dev.lanbridge.mobile;

import android.annotation.SuppressLint;
import android.app.Dialog;
import android.content.Context;
import android.os.CancellationSignal;
import androidx.credentials.*;
import androidx.credentials.exceptions.GetCredentialException;
import com.google.android.libraries.identity.googleid.GetSignInWithGoogleOption;
import com.google.android.libraries.identity.googleid.GoogleIdTokenCredential;
import android.content.res.AssetManager;
import android.view.WindowManager;
import android.webkit.*;
import java.io.*;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.security.cert.CertificateFactory;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import javax.net.ssl.*;
import org.json.JSONObject;

// Isolated from paired peers, external pages and the transfer WebView.
// Only bundled UI files are visible. The API is pinned to this debug build's issuer.
public final class AccountDialog extends Dialog {
    private static final String ORIGIN = BuildConfig.ACCOUNT_ORIGIN;
    private static final String UI = "https://accounts.invalid/";
    private static final String APP = "LANBRIDGE";
    private static final ExecutorService worker = Executors.newSingleThreadExecutor();
    private static String session;
    private static SSLSocketFactory sockets;
    private final WebView page;
    private final Context activity;
    private final CancellationSignal cancellation = new CancellationSignal();
    private final boolean night;
    private volatile boolean closed;

    @SuppressLint("SetJavaScriptEnabled")
    public AccountDialog(Context context, boolean dark) {
        super(context, android.R.style.Theme_Material_NoActionBar);
        activity = context;
        night = dark;
        page = new WebView(context);
        setContentView(page);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        page.setBackgroundColor(dark ? 0xff211c30 : 0xfffffbf4);
        WebSettings settings = page.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setCacheMode(WebSettings.LOAD_NO_CACHE);
        page.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) { return true; }
            @Override public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) {
                String uri = r.getUrl().toString();
                if (uri.startsWith(UI)) {
                    String filename = uri.substring(UI.length());
                    if (filename.matches("index\\.html|account\\.css|(panel|sync|account|backup|product|remote)\\.js")) {
                        String mime = filename.endsWith(".js") ? "application/javascript"
                                : filename.endsWith(".css") ? "text/css" : "text/html";
                        try {
                            return new WebResourceResponse(mime, "UTF-8", context.getAssets().open("account/" + filename));
                        } catch (IOException ignored) { }
                    }
                }
                return new WebResourceResponse("text/plain", "UTF-8", new ByteArrayInputStream(new byte[0]));
            }
        });
        page.addJavascriptInterface(new Bridge(), "AccountHost");

        setOnDismissListener(d -> {
            closed = true;
            cancellation.cancel();
            page.stopLoading();
            page.removeJavascriptInterface("AccountHost");
            page.removeJavascriptInterface("AndroidNotes");
            page.destroy();
        });
        page.loadUrl(UI + "index.html");
    }

    private final class Bridge {
        @JavascriptInterface public void google(String id, String client, String nonce) {
            if (closed || !id.matches("[0-9a-f-]{36}") ||
                    !client.matches("[0-9]+-[a-z0-9]+[.]apps[.]googleusercontent[.]com") ||
                    !nonce.matches("[A-Za-z0-9_-]{20,128}")) return;
            page.post(() -> {
                if (closed) return;
                try {
                    GetSignInWithGoogleOption option = new GetSignInWithGoogleOption.Builder(client)
                            .setNonce(nonce).build();
                    GetCredentialRequest request = new GetCredentialRequest.Builder()
                            .addCredentialOption(option).build();
                    CredentialManager.create(activity).getCredentialAsync(activity, request, cancellation,
                            androidx.core.content.ContextCompat.getMainExecutor(activity),
                            new CredentialManagerCallback<GetCredentialResponse, GetCredentialException>() {
                                @Override public void onResult(GetCredentialResponse result) {
                                    try {
                                        Credential credential = result.getCredential();
                                        if (credential instanceof CustomCredential &&
                                                GoogleIdTokenCredential.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL.equals(credential.getType())) {
                                            String token = GoogleIdTokenCredential.createFrom(credential.getData()).getIdToken();
                                            returnGoogle(id, token);
                                            return;
                                        }
                                    } catch (Exception ignored) { }
                                    returnGoogle(id, "");
                                }
                                @Override public void onError(GetCredentialException e) { returnGoogle(id, ""); }
                            });
                } catch (Exception ignored) { returnGoogle(id, ""); }
            });
        }
        private void returnGoogle(String id, String token) {
            if (!closed) page.evaluateJavascript("window['cb" + id + "']?.(" + JSONObject.quote(token) + ")", null);
        }
        // Only this bundled, non-navigable dialog can request clipboard access.
        @JavascriptInterface public String pasteText() {
            if (closed || !page.hasWindowFocus()) return "";
            android.content.ClipboardManager cm = activity.getSystemService(android.content.ClipboardManager.class);
            android.content.ClipData clip = cm.getPrimaryClip();
            if (clip == null || clip.getItemCount() == 0) return "";
            CharSequence value = clip.getItemAt(0).getText();
            if (value == null) return "";
            if (value.length() > 16384) return null;
            return value.toString();
        }
        @JavascriptInterface public boolean copyText(String value) {
            if (closed || !page.hasWindowFocus() || value == null || value.length() > 16384) return false;
            android.content.ClipboardManager cm = activity.getSystemService(android.content.ClipboardManager.class);
            cm.setPrimaryClip(android.content.ClipData.newPlainText("Remote Bridge", value));
            return true;
        }
        @JavascriptInterface public boolean dark() { return night; }
        @JavascriptInterface public void close() { page.post(AccountDialog.this::dismiss); }
        @JavascriptInterface public void call(String id, String route, String method, String owner, String data) {
            if (closed || !id.matches("[0-9a-f-]{36}") || data.length() > 10 * 1024 * 1024
                    || !owner.matches("[A-Za-z0-9_-]{0,32}")
                    || !(method+" "+route).matches("GET (google-config|session|devices|data|sync|stats)|PUT (remote-key|data|profile|sync)|DELETE (remote-clip|data|sync)|POST (remote-clip|google-start|google-finish|google-enroll|google-unlink|login|register|password|revoke|logout|presence|confirm-pair|refresh-code|verify-device|remove-device|erase)")) return;
            worker.execute(() -> {
                if (closed) return;
                String answer;
                try { answer = send(getContext().getApplicationContext(), route, method, owner, data).toString(); }
                catch (Exception ignored) { answer = "{\"status\":0}"; }
                String js = "window['cb"+id+"']?.("+answer+")";
                page.post(() -> { if (!closed) page.evaluateJavascript(js, null); });
            });
        }
    }

    private static JSONObject send(Context context, String route, String method, String owner, String data) throws Exception {
        AssetManager assets = context.getAssets();
        String prefix = "__Host-"+APP.toLowerCase(java.util.Locale.ROOT)+"-session=";
        if (session == null) session = SessionStore.load(context, prefix);
        if (sockets == null && ORIGIN.equals("https://localhost:8443")) {
            KeyStore store = KeyStore.getInstance(KeyStore.getDefaultType());
            store.load(null, null);
            try (InputStream in = assets.open("account/issuer.crt")) {
                store.setCertificateEntry("local", CertificateFactory.getInstance("X.509").generateCertificate(in));
            }
            TrustManagerFactory managers = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
            managers.init(store);
            SSLContext ssl = SSLContext.getInstance("TLS");
            ssl.init(null, managers.getTrustManagers(), null);
            sockets = ssl.getSocketFactory();
        }
        HttpsURLConnection conn = (HttpsURLConnection)new URL(ORIGIN+"/api/"+route).openConnection(java.net.Proxy.NO_PROXY);
        try {
            if (sockets != null) conn.setSSLSocketFactory(sockets);
            conn.setInstanceFollowRedirects(false);
            conn.setUseCaches(false);
            conn.setConnectTimeout(5000);
            conn.setReadTimeout(35000);
            conn.setRequestMethod(method);
            conn.setRequestProperty("Origin", ORIGIN);
            conn.setRequestProperty("X-Requested-With", APP);
            conn.setRequestProperty("X-Account", owner);
            conn.setRequestProperty("Content-Type", "application/json");
            if (!session.isEmpty()) conn.setRequestProperty("Cookie", session);
            if (!data.isEmpty()) {
                byte[] bytes = data.getBytes(StandardCharsets.UTF_8);
                conn.setDoOutput(true);
                conn.setFixedLengthStreamingMode(bytes.length);
                try (OutputStream out = conn.getOutputStream()) { out.write(bytes); }
            }
            int code = conn.getResponseCode();
            String cookie = conn.getHeaderField("Set-Cookie");
            if (code == 401 && route.equals("session")) {
                session = "";
                SessionStore.save(context, session);
            } else if (cookie != null && cookie.startsWith(prefix)) {
                String value = cookie.split(";", 2)[0];
                session = SessionStore.valid(value, prefix) ? value : "";
                SessionStore.save(context, session);
            }
            JSONObject result = new JSONObject().put("status", code);
            if (code == 200) {
                try (InputStream in = conn.getInputStream(); ByteArrayOutputStream output = new ByteArrayOutputStream()) {
                    byte[] block = new byte[8192];
                    int count;
                    while ((count = in.read(block)) != -1) {
                        if (output.size()+count > 11 * 1024 * 1024) throw new IOException();
                        output.write(block, 0, count);
                    }
                    result.put("body", output.toString("UTF-8"));
                }
            }
            return result;
        } finally { conn.disconnect(); }
    }
}
