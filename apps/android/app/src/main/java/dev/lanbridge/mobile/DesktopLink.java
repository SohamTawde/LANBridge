package dev.lanbridge.mobile;

import android.webkit.*;
import java.io.*;
import java.security.*;
import java.security.cert.*;
import java.util.*;
import javax.net.ssl.*;
import okhttp3.*;
import org.json.JSONObject;

// Only the bundled workspace can use this bridge. No arbitrary URLs or cookie reads.
final class DesktopLink {
  private final String origin, cookie;
  private final OkHttpClient client;
  private final WebView view;
  private volatile WebSocket current;
  private boolean disposed;

  static final class Pin implements X509TrustManager {
    private final String expected;
    Pin(String value) throws IOException {
      if (value == null || !value.matches("[a-f0-9]{64}")) throw new IOException("Missing desktop identity");
      expected = value;
    }
    public X509Certificate[] getAcceptedIssuers() { return new X509Certificate[0]; }
    public void checkClientTrusted(X509Certificate[] chain, String auth) throws CertificateException {
      throw new CertificateException();
    }
    public void checkServerTrusted(X509Certificate[] chain, String auth) throws CertificateException {
      if (chain == null || chain.length == 0) throw new CertificateException();
      chain[0].checkValidity();
      try {
        byte[] digest = MessageDigest.getInstance("SHA-256").digest(chain[0].getEncoded());
        if (!expected.equals(String.format(Locale.ROOT, "%064x", new java.math.BigInteger(1, digest))))
          throw new CertificateException("Desktop identity changed");
      } catch (NoSuchAlgorithmException e) { throw new CertificateException(e); }
    }
    SSLSocketFactory factory() throws IOException {
      try {
        SSLContext context = SSLContext.getInstance("TLS");
        context.init(null, new TrustManager[]{this}, null);
        return context.getSocketFactory();
      } catch (GeneralSecurityException e) { throw new IOException(e); }
    }
  }

  static OkHttpClient client(String value) throws IOException {
    Pin pin = new Pin(value);
    return new OkHttpClient.Builder().sslSocketFactory(pin.factory(), pin)
        .followRedirects(false).followSslRedirects(false).retryOnConnectionFailure(false)
        .pingInterval(30, java.util.concurrent.TimeUnit.SECONDS).build();
  }

  static String pair(String url, String pin) throws IOException {
    try (Response response = client(pin).newCall(new Request.Builder().url(url).build()).execute()) {
      String header = response.header("Set-Cookie");
      if (response.code() != 303 || header == null || !header.startsWith("lb_session="))
        throw new IOException("Invitation expired");
      return header.split(";", 2)[0];
    }
  }

  DesktopLink(WebView view, String origin, String cookie, String pin) throws IOException {
    this.view = view;
    this.origin = origin;
    this.cookie = cookie;
    client = client(pin);
  }

  private Request.Builder request(String path) {
    return new Request.Builder().url(origin + path).header("Cookie", cookie).header("Origin", origin);
  }

  WebResourceResponse resource(String path) {
    try {
      Request.Builder req = request(path);
      if (path.equals("/")) req.head();
      Response response = client.newCall(req.build()).execute();
      String type = response.header("Content-Type", "application/octet-stream").split(";")[0];
      return new WebResourceResponse(type, null, response.code(), "Desktop response",
          Collections.singletonMap("Cache-Control", "no-store"), response.body().byteStream());
    } catch (IOException e) {
      return new WebResourceResponse("text/plain", "UTF-8", 503, "Offline", null, new ByteArrayInputStream(new byte[0]));
    }
  }

  private void emit(WebSocket socket, String type, String text) {
    view.post(() -> {
      if (socket == current)
        view.evaluateJavascript("window.desktopEvent('" + type + "'," + JSONObject.quote(text) + ")", null);
    });
  }
  @JavascriptInterface public synchronized void connect() {
    if (disposed) return;
    if (current != null) current.cancel();
    current = client.newWebSocket(request("/ws").build(), new WebSocketListener() {
      public void onOpen(WebSocket s, Response r) { emit(s, "open", ""); }
      public void onMessage(WebSocket s, String text) { emit(s, "message", text); }
      public void onClosing(WebSocket s, int code, String reason) { s.close(1000, null); }
      public void onClosed(WebSocket s, int code, String reason) { emit(s, "close", ""); }
      public void onFailure(WebSocket s, Throwable error, Response r) {
        emit(s, "close", r != null && r.code() == 401 || error instanceof SSLException ? "pair" : "");
      }
    });
  }
  @JavascriptInterface public synchronized boolean send(String value) {
    return current != null && current.send(value);
  }
  void revoke() {
    // Use an independent dispatcher so disposing the workspace cannot cancel logout.
    Request logout = request("/api/disconnect").post(RequestBody.create(null, new byte[0])).build();
    new Thread(() -> {
      try (Response ignored = client.newBuilder().dispatcher(new Dispatcher()).build()
          .newCall(logout).execute()) {
        // The saved session is also removed locally when the desktop is offline.
      } catch (IOException ignored) {}
    }).start();
  }
  synchronized void dispose() {
    disposed = true;
    if (current != null) current.cancel();
    current = null;
    client.dispatcher().cancelAll();
    client.connectionPool().evictAll();
  }
}