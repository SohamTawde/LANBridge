package dev.lanbridge.mobile;

import android.app.*;
import android.content.*;
import android.graphics.Color;
import android.net.Uri;
import android.os.Bundle;
import android.view.*;
import android.webkit.*;
import android.widget.*;
import com.google.zxing.integration.android.IntentIntegrator;
import com.google.zxing.integration.android.IntentResult;
import java.io.*;
import java.net.HttpURLConnection;
import java.net.URI;
import java.net.URL;
import java.util.ArrayList;
import java.util.concurrent.*;

public final class MainActivity extends Activity {
  private static final int PICK = 10, SAVE = 11;
  private final ExecutorService transfers = Executors.newSingleThreadExecutor();
  private static final String HOME = "https://mobile.lanbridge.invalid";
  private WebView web;
  private LinearLayout page;
  private TextView message;
  private EditText invitation;
  private String origin, download;
  private ValueCallback<Uri[]> selection;

  @Override
  public void onCreate(Bundle state) {
    setTheme(R.style.AppTheme);
    super.onCreate(state);
    page = new LinearLayout(this);
    getWindow().setStatusBarColor(Color.rgb(10, 10, 12));
    page.setOrientation(LinearLayout.VERTICAL);
    page.setBackgroundColor(Color.rgb(10, 10, 12));
    page.setOnApplyWindowInsetsListener((v, insets) -> {
      v.setPadding(insets.getSystemWindowInsetLeft(), insets.getSystemWindowInsetTop(),
          insets.getSystemWindowInsetRight(), insets.getSystemWindowInsetBottom());
      return insets;
    });
    setContentView(page);
    String shared = Intent.ACTION_SEND.equals(getIntent().getAction())
        ? getIntent().getStringExtra(Intent.EXTRA_TEXT)
        : null;
    String saved = getPreferences(0).getString("desktop", "");
    if (shared == null && base(saved) != null)
      open(saved);
    else if (shared != null)
      pairing(shared);
    else
      open(HOME + "/mobile/index.html");
    if (state != null)
      download = state.getString("download");
  }
  @Override
  protected void onSaveInstanceState(Bundle state) {
    super.onSaveInstanceState(state);
    state.putString("download", download);
  }
  private int dp(int value) {
    return Math.round(value * getResources().getDisplayMetrics().density);
  }
  private TextView label(String text, int size) {
    TextView v = new TextView(this);
    v.setText(text);
    v.setTextSize(size);
    v.setTextColor(Color.rgb(235, 235, 240));
    return v;
  }
  private android.graphics.drawable.GradientDrawable surface(int color, int radius) {
    android.graphics.drawable.GradientDrawable shape = new android.graphics.drawable.GradientDrawable();
    shape.setColor(color);
    shape.setCornerRadius(dp(radius));
    return shape;
  }
  private void addRow(LinearLayout panel, View child, int margin, int height) {
    LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1, height < 0 ? height : dp(height));
    params.topMargin = dp(margin);
    panel.addView(child, params);
  }
  private Button button(String title, boolean primary, Runnable action) {
    Button b = new Button(this);
    b.setAllCaps(false);
    b.setTextColor(primary ? 0xff0a0a0c : 0xfff4f4f5);
    b.setBackground(new android.graphics.drawable.RippleDrawable(
        android.content.res.ColorStateList.valueOf(0x309999aa),
        surface(primary ? 0xfff4f4f5 : 0xff23252c, 14), null));
    b.setText(title);
    b.setOnClickListener(v -> action.run());
    return b;
  }
  private void releaseWeb() {
    if (selection != null) {
      selection.onReceiveValue(null);
      selection = null;
    }
    if (web != null) {
      page.removeView(web);
      web.stopLoading();
      web.destroy();
      web = null;
    }
    page.removeAllViews();
  }
  private void pairing(String initial) {
    releaseWeb();
    origin = null;
    LinearLayout panel = new LinearLayout(this);
    panel.setOrientation(LinearLayout.VERTICAL);
    panel.setPadding(dp(24), dp(36), dp(24), dp(16));
    ScrollView scroll = new ScrollView(this);
    scroll.addView(panel);
    page.addView(scroll);
    ImageView logo = new ImageView(this);
    logo.setImageResource(R.mipmap.ic_launcher);
    panel.addView(logo, new LinearLayout.LayoutParams(dp(52), dp(52)));
    TextView title = label("Pair a desktop", 36);
    title.setTypeface(android.graphics.Typeface.DEFAULT, android.graphics.Typeface.BOLD);
    title.setPadding(0, dp(18), 0, dp(8));
    panel.addView(title);
    panel.addView(label("On Windows, choose Pair phone via QR. Scan the invitation while both devices "
                        + "are on the same Wi-Fi.",
        16));
    addRow(panel, button("Scan desktop QR code", true,
        ()
            -> new IntentIntegrator(this)
                   .setDesiredBarcodeFormats(IntentIntegrator.QR_CODE)
                   .setPrompt("Scan your LANBridge desktop invitation")
                   .setBeepEnabled(false)
                   .setCaptureActivity(PortraitCaptureActivity.class)
                   .setOrientationLocked(true)
                   .initiateScan()), 24, 52);
    invitation = new EditText(this);
    invitation.setTextColor(Color.WHITE);
    invitation.setHintTextColor(Color.LTGRAY);
    invitation.setSingleLine(true);
    invitation.setHint("Paste invitation URL");
    invitation.setText(initial);
    invitation.setInputType(
        android.text.InputType.TYPE_CLASS_TEXT | android.text.InputType.TYPE_TEXT_VARIATION_URI);
    invitation.setBackground(surface(0xff17191d, 12));
    invitation.setPadding(dp(14), 0, dp(14), 0);
    addRow(panel, invitation, 18, 52);
    addRow(panel, button("Connect", false, () -> join(invitation.getText().toString())), 10, 48);
    message = label("", 15);
    panel.addView(message);
  }
  // Only literal private/link-local IPv4 endpoints may load in the app.
  private static String base(String value) {
    if (value == null)
      return null;
    try {
      URI u = new URI(value);
      if (!"http".equals(u.getScheme()) || u.getUserInfo() != null || u.getHost() == null
          || u.getPort() < 1 || u.getPort() > 65535)
        return null;
      String[] parts = u.getHost().split("\\.", -1);
      if (parts.length != 4)
        return null;
      int[] ip = new int[4];
      for (int i = 0; i < 4; i++) {
        if (!parts[i].matches("0|[1-9][0-9]{0,2}"))
          return null;
        ip[i] = Integer.parseInt(parts[i]);
        if (ip[i] > 255)
          return null;
      }
      if (!(ip[0] == 10 || ip[0] == 192 && ip[1] == 168
              || ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31 || ip[0] == 169 && ip[1] == 254))
        return null;
      return "http://" + u.getHost() + ":" + u.getPort();
    } catch (Exception ignored) {
      return null;
    }
  }
  private void join(String input) {
    String url = input.trim();
    String host = base(url);
    if (host == null
        || !url.matches(java.util.regex.Pattern.quote(host) + "/pair\\?t=[0-9a-f]{64}")) {
      message.setText("Use the complete invitation from the Windows app or lanbridge qr.");
      return;
    }
    open(url);
  }
  private void open(String url) {
    releaseWeb();
    final boolean offline = url.equals(HOME + "/mobile/index.html");
    origin = offline ? HOME : base(url);
    final String allowed = origin;
    web = new WebView(this);
    web.setBackgroundColor(0xff0a0a0c);
    web.setAlpha(0);
    page.addView(web, new LinearLayout.LayoutParams(-1, 0, 1));
    WebSettings settings = web.getSettings();
    settings.setJavaScriptEnabled(true);
    settings.setDomStorageEnabled(true);
    settings.setAllowFileAccess(false);
    settings.setAllowContentAccess(false);
    CookieManager.getInstance().setAcceptCookie(true);
    CookieManager.getInstance().setAcceptThirdPartyCookies(web, false);
    web.setWebViewClient(new WebViewClient() {
      @Override
      public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest r) {
        String next = r.getUrl().toString();
        if (r.isForMainFrame() && r.hasGesture() && next.equals(allowed + "/mobile/bluetooth")) {
          startActivity(new Intent(MainActivity.this, BluetoothReceiveActivity.class));
          return true;
        }
        if (r.isForMainFrame() && r.hasGesture() && next.equals(allowed + "/mobile/pair")) {
          pairing("");
          return true;
        }
        if (!allowed.equals(base(next))) {
          if (r.isForMainFrame()) {
            pairing("");
            message.setText("Scan the other desktop’s invitation to switch.");
          }
          return true;
        }
        if (r.isForMainFrame() && r.hasGesture()
            && r.getUrl().getPath().matches("/api/files/[a-f0-9]{32}")) {
          save(next, "LANBridge item");
          return true;
        }
        return false;
      }
      @Override
      public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest r) {
        String address = r.getUrl().toString();
        for (String name : new String[]{"index.html", "style.css", "app.js"}) {
          if (address.equals(allowed + "/mobile/" + name)) {
            try {
              String type = name.endsWith(".html") ? "text/html" : name.endsWith(".css") ? "text/css" : "application/javascript";
              return new WebResourceResponse(type, "UTF-8", getAssets().open("mobile/" + name));
            } catch (IOException ignored) { break; }
          }
        }
        return !offline && allowed.equals(base(address)) ? null
            : new WebResourceResponse("text/plain", "UTF-8", new ByteArrayInputStream(new byte[0]));
      }
      @Override
      public void onPageFinished(WebView view, String address) {
        if ((allowed + "/").equals(address) && view == web) {
          getPreferences(0).edit().putString("desktop", allowed + "/").apply();
          CookieManager.getInstance().flush();
          view.loadUrl(allowed + "/mobile/index.html");
          return;
        }
      }
      @Override
      public void onPageCommitVisible(WebView view, String address) {
        if (view == web && !address.equals(allowed + "/")) {
          view.animate().alpha(1).setDuration(180).start();
        }
      }
      @Override
      public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
        if (!offline && request.isForMainFrame() && view == web) {
          view.post(() -> {
            if (view == web) open(HOME + "/mobile/index.html");
          });
        }
      }
      @Override
      public void onReceivedHttpError(WebView view, WebResourceRequest r, WebResourceResponse res) {
        if (r.isForMainFrame() && (res.getStatusCode() == 401 || res.getStatusCode() == 403))
          view.post(() -> {
            if (web == view) {
              getPreferences(0).edit().remove("desktop").apply();
              pairing("");
              message.setText("Pair again with a fresh desktop invitation.");
            }
          });
      }
    });
    web.setWebChromeClient(new WebChromeClient() {
      @Override
      public boolean onShowFileChooser(
          WebView w, ValueCallback<Uri[]> cb, FileChooserParams params) {
        if (selection != null)
          selection.onReceiveValue(null);
        selection = cb;
        Intent pick = new Intent(Intent.ACTION_OPEN_DOCUMENT)
                          .addCategory(Intent.CATEGORY_OPENABLE)
                          .setType("*/*")
                          .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
        try {
          startActivityForResult(pick, PICK);
        } catch (ActivityNotFoundException e) {
          selection = null;
          cb.onReceiveValue(null);
        }
        return true;
      }
    });
    // The server uses application/octet-stream for shared files. Preserve the
    // supplied filename instead of letting WebView replace its extension with .bin.
    web.setDownloadListener(
        (link, agent, disposition, type,
            length) -> save(link, URLUtil.guessFileName(link, disposition, null)));
    web.loadUrl(url);
  }
  private void save(String url, String name) {
    if (download != null || origin == null || !origin.equals(base(url))
        || !Uri.parse(url).getPath().matches("/api/files/[a-f0-9]{32}"))
      return;
    download = url;
    try {
      startActivityForResult(new Intent(Intent.ACTION_CREATE_DOCUMENT)
                                 .addCategory(Intent.CATEGORY_OPENABLE)
                                 .setType("application/octet-stream")
                                 .putExtra(Intent.EXTRA_TITLE, name),
          SAVE);
    } catch (ActivityNotFoundException e) {
      download = null;
      toast("No file picker available.");
    }
  }
  private void toast(String text) {
    runOnUiThread(() -> Toast.makeText(this, text, Toast.LENGTH_LONG).show());
  }
  @Override
  protected void onActivityResult(int req, int result, Intent data) {
    super.onActivityResult(req, result, data);
    IntentResult scan = IntentIntegrator.parseActivityResult(req, result, data);
    if (scan != null) {
      if (scan.getContents() != null && invitation != null)
        join(scan.getContents());
      return;
    }
    if (req == PICK && selection != null) {
      ArrayList<Uri> uris = new ArrayList<>();
      if (result == RESULT_OK && data != null) {
        if (data.getClipData() != null) {
          for (int i = 0; i < data.getClipData().getItemCount(); i++)
            uris.add(data.getClipData().getItemAt(i).getUri());
        } else if (data.getData() != null)
          uris.add(data.getData());
      }
      uris.removeIf(u -> u == null || !"content".equals(u.getScheme()));
      selection.onReceiveValue(uris.isEmpty() ? null : uris.toArray(new Uri[0]));
      selection = null;
    }
    if (req == SAVE) {
      String url = download;
      download = null;
      if (result != RESULT_OK || data == null || data.getData() == null || url == null
          || !java.util.Objects.equals(origin, base(url)))
        return;
      Uri dest = data.getData();
      String cookie = CookieManager.getInstance().getCookie(url);
      transfers.execute(() -> {
        HttpURLConnection c = null;
        try {
          c = (HttpURLConnection) new URL(url).openConnection();
          c.setInstanceFollowRedirects(false);
          c.setConnectTimeout(10000);
          c.setReadTimeout(30000);
          if (cookie != null)
            c.setRequestProperty("Cookie", cookie);
          if (c.getResponseCode() != 200)
            throw new IOException();
          try (InputStream in = c.getInputStream();
               OutputStream out = getContentResolver().openOutputStream(dest, "wt")) {
            if (out == null)
              throw new IOException();
            byte[] b = new byte[65536];
            int n;
            while ((n = in.read(b)) != -1) out.write(b, 0, n);
          }
          toast("File saved");
        } catch (Exception e) {
          toast("Download interrupted. Choose the item again to retry.");
        } finally {
          if (c != null)
            c.disconnect();
        }
      });
    }
  }
  @Override
  public void onBackPressed() {
    if (web == null) {
      open(HOME + "/mobile/index.html");
      return;
    }
    super.onBackPressed();
  }
  @Override
  protected void onDestroy() {
    releaseWeb();
    transfers.shutdown();
    super.onDestroy();
  }
}
