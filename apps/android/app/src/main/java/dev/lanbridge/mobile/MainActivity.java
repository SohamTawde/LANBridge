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
import android.bluetooth.BluetoothDevice;
import android.bluetooth.BluetoothAdapter;
import android.bluetooth.BluetoothManager;
import android.content.pm.PackageManager;
import android.os.Build;
import java.net.URI;
import java.util.ArrayList;

public final class MainActivity extends Activity {
  private static final int PICK = 10, SAVE = 11, NEARBY_PICK = 12, BLUETOOTH_PERMISSION = 13, NOTIFICATIONS = 14, DISCOVERY_PERMISSION = 15;
  private Intent pendingTransfer;
  private String nearbyDevice;
  private Runnable stopNearbyScan;
  private static final String HOME = "https://mobile.lanbridge.invalid";
  private WebView web;
  private DesktopLink link;
  private int generation;
  private LinearLayout page;
  private TextView message;
  private EditText invitation;
  private String origin, download;
  private ValueCallback<Uri[]> selection;
  private boolean transferObserverRegistered;
  private final BroadcastReceiver transferObserver = new BroadcastReceiver() {
    @Override public void onReceive(Context context, Intent intent) { refreshTransferQueue(); }
  };

  private void refreshTransferQueue() {
    if (web == null) return;
    web.evaluateJavascript("window.renderNativeUploads?.(" + TransferService.uploadSnapshot() + ")", null);
  }

  @Override
  protected void onStart() {
    super.onStart();
    IntentFilter filter = new IntentFilter(TransferService.CHANGED);
    androidx.core.content.ContextCompat.registerReceiver(this, transferObserver, filter,
        getPackageName() + ".TRANSFER_STATUS", null, androidx.core.content.ContextCompat.RECEIVER_NOT_EXPORTED);
    transferObserverRegistered = true;
    refreshTransferQueue();
  }

  @Override
  protected void onStop() {
    if (transferObserverRegistered) {
      unregisterReceiver(transferObserver);
      transferObserverRegistered = false;
    }
    super.onStop();
  }

  @Override
  public void onCreate(Bundle state) {
    setTheme(R.style.AppTheme);
    super.onCreate(state);
    if (Build.VERSION.SDK_INT >= 31) getSplashScreen().setOnExitAnimationListener(view -> view.remove());
    page = new LinearLayout(this);
    PrismTheme.applyWindow(this);
    page.setOrientation(LinearLayout.VERTICAL);
    page.setBackgroundColor(color(0xfffbf8f4, 0xff14101d));
    if (Build.VERSION.SDK_INT >= 30) {
      getWindow().setDecorFitsSystemWindows(false);
      page.setOnApplyWindowInsetsListener((v, insets) -> {
        android.graphics.Insets safe = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
        android.graphics.Insets keyboard = insets.getInsets(WindowInsets.Type.ime());
        v.setPadding(safe.left, safe.top, safe.right, Math.max(safe.bottom, keyboard.bottom));
        return WindowInsets.CONSUMED;
      });
    }
    setContentView(page);
    String shared = Intent.ACTION_SEND.equals(getIntent().getAction())
        ? getIntent().getStringExtra(Intent.EXTRA_TEXT)
        : null;
    String saved = getPreferences(0).getString("desktop", "");
    if (shared == null && base(saved) != null)
      open(base(saved) + "/mobile/index.html");
    else if (shared != null)
      pairing(shared);
    else
      open(HOME + "/mobile/index.html");
    if (state == null && Intent.ACTION_MAIN.equals(getIntent().getAction())) BridgeLaunch.show(this);
    if (state != null) {
      download = state.getString("download");
      nearbyDevice = state.getString("nearbyDevice");
    }
  }
  @Override
  protected void onSaveInstanceState(Bundle state) {
    super.onSaveInstanceState(state);
    state.putString("download", download);
    state.putString("nearbyDevice", nearbyDevice);
  }
  private int color(int light, int dark) {
    return PrismTheme.color(this, light, dark);
  }

  private void applyWebTheme(WebView view, Runnable after) {
    boolean dark = PrismTheme.isDark(this);
    int background = color(0xfffbf8f4, 0xff14101d);
    page.setBackgroundColor(background);
    view.setBackgroundColor(background);
    PrismTheme.applyWindow(this);
    String mode = dark ? "dark" : "light";
    String nextMode = dark ? "light" : "dark";
    String icon = dark ? "☀" : "☾";
    view.evaluateJavascript("(function(){document.documentElement.dataset.theme='" + mode
        + "';const toggle=document.getElementById('mobile-theme-toggle');if(toggle){"
        + "toggle.setAttribute('aria-label','Switch to " + nextMode + " theme');"
        + "toggle.firstElementChild.textContent='" + icon + "';}})()", result -> {
          if (web == view && after != null) after.run();
        });
  }

  private int dp(int value) {
    return Math.round(value * getResources().getDisplayMetrics().density);
  }
  private TextView label(String text, int size) {
    TextView v = new TextView(this);
    v.setText(text);
    v.setTextSize(size);
    v.setTextColor(color(0xff211345, 0xfff8f2fc));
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
    b.setTextColor(primary ? Color.WHITE : color(0xff211345, 0xfff8f2fc));
    b.setBackground(new android.graphics.drawable.RippleDrawable(
        android.content.res.ColorStateList.valueOf(0x309999aa),
        surface(primary ? color(0xff6037ec, 0xff7144f4) : color(0xffe8dbff, 0xff41305e), 14), null));
    b.setText(title);
    b.setOnClickListener(v -> action.run());
    return b;
  }
  private void releaseWeb() {
    generation++;
    if (link != null) { link.dispose(); link = null; }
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
    invitation.setTextColor(color(0xff211345, 0xfff8f2fc));
    invitation.setHintTextColor(color(0xff655678, 0xffb8a7c8));
    invitation.setSingleLine(true);
    invitation.setHint("Paste invitation URL");
    invitation.setText(initial);
    invitation.setInputType(
        android.text.InputType.TYPE_CLASS_TEXT | android.text.InputType.TYPE_TEXT_VARIATION_URI);
    invitation.setBackground(surface(color(0xfffffdfa, 0xff1b1527), 12));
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
      if (!"https".equals(u.getScheme()) || u.getUserInfo() != null || u.getHost() == null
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
      return "https://" + u.getHost() + ":" + u.getPort();
    } catch (Exception ignored) {
      return null;
    }
  }
  private void join(String input) {
    String url = input.trim();
    String host = base(url);
    if (host == null
        || !url.matches(java.util.regex.Pattern.quote(host) + "/pair\\?t=[0-9a-f]{64}#[0-9a-f]{64}")) {
      message.setText("Use the complete invitation from the Windows app or lanbridge qr.");
      return;
    }
    String pin = URI.create(url).getFragment();
    int attempt = ++generation;
    message.setText("Verifying desktop…");
    new Thread(() -> {
      try {
        String session = DesktopLink.pair(url.substring(0, url.indexOf('#')), pin);
        runOnUiThread(() -> {
          if (generation != attempt || isDestroyed()) return;
          if (link != null) link.revoke();
          getPreferences(0).edit().putString("desktop", host).putString("pin", pin)
              .putString("session", session).apply();
          open(host + "/mobile/index.html");
        });
      } catch (IOException e) {
        runOnUiThread(() -> {
          if (generation == attempt && !isDestroyed())
            message.setText("Could not verify desktop. Scan a fresh QR code.");
        });
      }
    }).start();
  }
  private void open(String url) {
    releaseWeb();
    final boolean offline = url.equals(HOME + "/mobile/index.html");
    origin = offline ? HOME : base(url);
    final String allowed = origin;
    final String appPage = allowed + "/mobile/index.html";
    final boolean[] ready = {false};
    web = new WebView(this);
    web.setBackgroundColor(color(0xfffbf8f4, 0xff14101d));

    page.addView(web, new LinearLayout.LayoutParams(-1, 0, 1));
    WebSettings settings = web.getSettings();
    settings.setJavaScriptEnabled(true);
    settings.setDomStorageEnabled(true);
    settings.setAllowFileAccess(false);
    settings.setAllowContentAccess(false);
    if (!offline) {
      try {
        link = new DesktopLink(web, allowed, getPreferences(0).getString("session", ""),
            getPreferences(0).getString("pin", ""));
        web.addJavascriptInterface(link, "DesktopSocket");
      } catch (IOException e) { pairing(""); return; }
    }
    final DesktopLink channel = link;
    settings.setCacheMode(WebSettings.LOAD_NO_CACHE);
    CookieManager.getInstance().setAcceptThirdPartyCookies(web, false);
    web.setWebViewClient(new WebViewClient() {
      @Override
      public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest r) {
        String next = r.getUrl().toString();
        if (r.isForMainFrame() && r.hasGesture() && next.equals(allowed + "/mobile/clear-finished")) {
          TransferService.clearFinished();
          refreshTransferQueue();
          return true;
        }
        if (r.isForMainFrame() && r.hasGesture() && !offline && next.equals(allowed + "/mobile/disconnect")) {
          prismDialog("Disconnect desktop?",
              "Pair again with a new invitation. Transfers already started can finish in the background.",
              null, "Cancel", null, "Disconnect", () -> disconnectDesktop(allowed)).show();
          return true;
        }
        if (r.isForMainFrame() && r.hasGesture() && next.equals(allowed + "/mobile/account")) {
          new AccountDialog(MainActivity.this, PrismTheme.isDark(MainActivity.this)).show();
          return true;
        }
        if (r.isForMainFrame() && r.hasGesture() && next.equals(allowed + "/mobile/theme")) {
          PrismTheme.toggle(MainActivity.this);
          applyWebTheme(view, null);
          return true;
        }
        if (r.isForMainFrame() && r.hasGesture() && next.equals(allowed + "/mobile/nearby-send")) {
          chooseNearbyDevice();
          return true;
        }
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
        return true;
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
        if (channel != null && !r.isForMainFrame() && allowed.equals(base(address))) {
          String path = r.getUrl().getPath();
          if (("HEAD".equals(r.getMethod()) && "/".equals(path)) ||
              ("GET".equals(r.getMethod()) && path.matches("/api/files/[a-f0-9]{32}")))
            return channel.resource(path);
        }
        return new WebResourceResponse("text/plain", "UTF-8", new ByteArrayInputStream(new byte[0]));
      }
      @Override
      public void onPageFinished(WebView view, String address) {
        if (view != web) return;
        if (!ready[0] && address.equals(appPage)) {
          ready[0] = true;
          applyWebTheme(view, null);
          refreshTransferQueue();
        }
      }
      @Override
      public void onPageCommitVisible(WebView view, String address) {
        if (view == web && address.equals(appPage)) {
          ready[0] = true;
          applyWebTheme(view, null);
          refreshTransferQueue();
        }
      }
      @Override
      public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
        if (view == web) {
          releaseWeb();
          pairing("");
          message.setText("The workspace stopped loading. Go back to reopen LANBridge.");
        }
        return true;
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
              getPreferences(0).edit().remove("desktop").remove("session").remove("pin").apply();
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
    WebView opening = web;
    opening.postDelayed(() -> {
      if (opening != web || ready[0]) return;
      if (offline) {
        pairing("");
        message.setText("The workspace did not load. Go back to retry.");
      } else {
        open(HOME + "/mobile/index.html");
      }
    }, 9000);
  }
  private void disconnectDesktop(String host) {
    if (link != null) link.revoke();
    getPreferences(0).edit().remove("desktop").remove("session").remove("pin").apply();
    open(HOME + "/mobile/index.html");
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
      selection.onReceiveValue(null);
      selection = null;
      String host = base(origin);
      if (host != null && !uris.isEmpty()) {
        String url = host + "/api/upload";
        Intent request = new Intent(this, TransferService.class).setAction(TransferService.UPLOAD)
            .putExtra("url", url).putExtra("origin", host)
            .putExtra("cookie", getPreferences(0).getString("session", ""))
            .putExtra("pin", getPreferences(0).getString("pin", ""));
        startFiles(request, uris);
      }
    }
    if (req == SAVE) {
      String url = download;
      download = null;
      if (result != RESULT_OK || data == null || data.getData() == null || url == null
          || !java.util.Objects.equals(origin, base(url)))
        return;
      Uri dest = data.getData();
      if (!"content".equals(dest.getScheme())) return;
      Intent request = new Intent(this, TransferService.class).setAction(TransferService.DOWNLOAD)
          .setData(dest).addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
          .putExtra("url", url).putExtra("destination", dest)
          .putExtra("cookie", getPreferences(0).getString("session", ""))
            .putExtra("pin", getPreferences(0).getString("pin", ""));
      startTransfer(request);
    }
    if (req == NEARBY_PICK) {
      String device = nearbyDevice;
      nearbyDevice = null;
      if (result != RESULT_OK || data == null || device == null || data.getData() == null
          || !"content".equals(data.getData().getScheme())) return;
      ArrayList<Uri> files = new ArrayList<>();
      files.add(data.getData());
      startFiles(new Intent(this, TransferService.class).setAction(TransferService.NEARBY)
          .putExtra("device", device), files);
    }
  }

  private void chooseNearbyDevice() {
    if (Build.VERSION.SDK_INT >= 31
        && checkSelfPermission(android.Manifest.permission.BLUETOOTH_CONNECT) != PackageManager.PERMISSION_GRANTED) {
      requestPermissions(new String[]{android.Manifest.permission.BLUETOOTH_CONNECT}, BLUETOOTH_PERMISSION);
      return;
    }
    BluetoothManager manager = getSystemService(BluetoothManager.class);
    android.bluetooth.BluetoothAdapter adapter = manager == null ? null : manager.getAdapter();
    if (adapter == null || !adapter.isEnabled()) { toast("Turn on Bluetooth to share nearby."); return; }
    ArrayList<BluetoothDevice> devices = new ArrayList<>(adapter.getBondedDevices());
    LinearLayout choices = new LinearLayout(this);
    choices.setOrientation(LinearLayout.VERTICAL);
    ScrollView scroll = new ScrollView(this);
    scroll.addView(choices);
    Runnable find = null;
    if (Build.VERSION.SDK_INT >= 31) find = () -> {
      if (checkSelfPermission(android.Manifest.permission.BLUETOOTH_SCAN) != PackageManager.PERMISSION_GRANTED)
        requestPermissions(new String[]{android.Manifest.permission.BLUETOOTH_SCAN}, DISCOVERY_PERMISSION);
      else scanNearby(adapter);
    };
    Dialog dialog = prismDialog("Send to a nearby phone",
        "Open Receive via Bluetooth on the other phone, then choose it here.",
        scroll, "Cancel", null, find == null ? null : "Find nearby", find);
    if (devices.isEmpty()) choices.addView(label("No paired devices", 15));
    for (BluetoothDevice device : devices) {
      Button choice = button(nearbyName(device), false, () -> {
        dialog.dismiss();
        pickNearbyFile(device);
      });
      addRow(choices, choice, 7, 46);
    }
    dialog.show();
  }

  private String nearbyName(BluetoothDevice device) {
    String name;
    try { name = device.getName(); }
    catch (SecurityException denied) { return "Bluetooth device"; }
    return name != null && !name.trim().isEmpty() ? name : "Bluetooth " + device.getAddress().substring(12);
  }

  private void pickNearbyFile(BluetoothDevice device) {
    nearbyDevice = device.getAddress();
    try {
      startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT)
          .addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"), NEARBY_PICK);
    } catch (ActivityNotFoundException e) { toast("No file picker available."); }
  }

  private void scanNearby(BluetoothAdapter adapter) {
    if (stopNearbyScan != null) stopNearbyScan.run();
    ArrayList<BluetoothDevice> devices = new ArrayList<>();
    ArrayAdapter<String> names = new ArrayAdapter<String>(this, android.R.layout.simple_list_item_1) {
      @Override public View getView(int position, View recycled, android.view.ViewGroup parent) {
        TextView row = (TextView) super.getView(position, recycled, parent);
        row.setTextColor(color(0xff211345, 0xfff8f2fc));
        return row;
      }
    };
    TextView hint = label("Searching… Make the receiving phone visible in LANBridge.", 15);
    hint.setPadding(dp(18), dp(14), dp(18), dp(10));
    ListView list = new ListView(this);
    list.addHeaderView(hint, null, false);
    list.setAdapter(names);
    Dialog picker = prismDialog("Nearby Bluetooth devices", null, list, "Cancel", null, null, null);
    BroadcastReceiver scan = new BroadcastReceiver() {
      @Override public void onReceive(Context context, Intent intent) {
        if (BluetoothAdapter.ACTION_DISCOVERY_FINISHED.equals(intent.getAction())) {
          hint.setText(devices.isEmpty() ? "No devices found. Make the receiver visible and try again."
              : "Choose the phone that has LANBridge open.");
          return;
        }
        BluetoothDevice device = intent.getParcelableExtra(BluetoothDevice.EXTRA_DEVICE);
        if (device != null && !devices.contains(device)) {
          devices.add(device);
          names.add(nearbyName(device));
        }
      }
    };
    IntentFilter filter = new IntentFilter(BluetoothDevice.ACTION_FOUND);
    filter.addAction(BluetoothAdapter.ACTION_DISCOVERY_FINISHED);
    if (Build.VERSION.SDK_INT >= 33) registerReceiver(scan, filter, Context.RECEIVER_EXPORTED);
    else registerReceiver(scan, filter);
    stopNearbyScan = () -> {
      stopNearbyScan = null;
      unregisterReceiver(scan);
      try { adapter.cancelDiscovery(); }
      catch (SecurityException denied) { /* Scan access was revoked while the picker was open. */ }
    };
    picker.setOnDismissListener(dialog -> { if (stopNearbyScan != null) stopNearbyScan.run(); });
    list.setOnItemClickListener((parent, view, position, id) -> {
      BluetoothDevice device = devices.get(position - 1);
      picker.dismiss();
      pickNearbyFile(device);
    });
    picker.show();
    try {
      if (!adapter.startDiscovery()) hint.setText("Could not start discovery. Check Bluetooth and try again.");
    } catch (SecurityException denied) {
      hint.setText("Allow nearby devices access and try again.");
    }
  }

  private Dialog prismDialog(String title, String detail, View body, String dismissLabel,
                             Runnable onDismiss, String actionLabel, Runnable action) {
    Dialog dialog = new Dialog(this);
    dialog.requestWindowFeature(Window.FEATURE_NO_TITLE);
    LinearLayout card = new LinearLayout(this);
    card.setOrientation(LinearLayout.VERTICAL);
    card.setPadding(dp(20), dp(20), dp(20), dp(20));
    card.setBackground(surface(color(0xfffffdfa, 0xff1b1527), 18));
    TextView heading = label(title, 22);
    heading.setTypeface(android.graphics.Typeface.DEFAULT, android.graphics.Typeface.BOLD);
    addRow(card, heading, 0, -2);
    if (detail != null) addRow(card, label(detail, 15), 10, -2);
    if (body != null) addRow(card, body, 12, 160);
    LinearLayout actions = new LinearLayout(this);
    actions.setGravity(Gravity.END);
    actions.addView(button(dismissLabel, false, () -> {
      dialog.dismiss();
      if (onDismiss != null) onDismiss.run();
    }), new LinearLayout.LayoutParams(-2, dp(48)));
    if (actionLabel != null) {
      LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-2, dp(48));
      params.leftMargin = dp(8);
      actions.addView(button(actionLabel, true, () -> {
        dialog.dismiss();
        action.run();
      }), params);
    }
    addRow(card, actions, 16, -2);
    dialog.setContentView(card);
    dialog.setOnCancelListener(ignored -> { if (onDismiss != null) onDismiss.run(); });
    dialog.setOnShowListener(ignored -> {
      Window window = dialog.getWindow();
      if (window != null) {
        window.setBackgroundDrawableResource(android.R.color.transparent);
        window.setLayout(Math.min(dp(440), getResources().getDisplayMetrics().widthPixels - dp(32)), -2);
      }
      card.setAlpha(0);
      card.setTranslationY(dp(10));
      card.animate().alpha(1).translationY(0).setDuration(180).start();
    });
    return dialog;
  }

  private void startFiles(Intent request, ArrayList<Uri> files) {
    ClipData access = ClipData.newRawUri("Transfer files", files.get(0));
    for (int i = 1; i < files.size(); i++) access.addItem(new ClipData.Item(files.get(i)));
    request.setClipData(access);
    request.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
    request.putParcelableArrayListExtra("files", files);
    startTransfer(request);
  }

  private void startTransfer(Intent request) {
    if (Build.VERSION.SDK_INT >= 33
        && checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        && !getPreferences(0).getBoolean("askedTransferNotifications", false)) {
      pendingTransfer = request;
      prismDialog("Keep the transfer running?",
          "LANBridge can keep sending while you lock your phone or leave the app. Allow notifications to see transfer progress.",
          null, "Cancel transfer", () -> pendingTransfer = null, "Continue", () -> {
            getPreferences(0).edit().putBoolean("askedTransferNotifications", true).apply();
            requestPermissions(new String[]{android.Manifest.permission.POST_NOTIFICATIONS}, NOTIFICATIONS);
          }).show();
      return;
    }
    launchTransfer(request);
  }

  private void launchTransfer(Intent request) {
    try {
      startForegroundService(request);
      if (web != null && (TransferService.UPLOAD.equals(request.getAction()) || TransferService.DOWNLOAD.equals(request.getAction())))
        web.evaluateJavascript("window.showNativeQueue?.()", null);
      toast("Transfer started");
    } catch (RuntimeException e) { toast("Could not start transfer. Reopen LANBridge and try again."); }
  }

  @Override
  public void onRequestPermissionsResult(int code, String[] permissions, int[] results) {
    super.onRequestPermissionsResult(code, permissions, results);
    if (code == BLUETOOTH_PERMISSION && results.length > 0
        && results[0] == PackageManager.PERMISSION_GRANTED) chooseNearbyDevice();
    if (code == DISCOVERY_PERMISSION && results.length > 0 && results[0] == PackageManager.PERMISSION_GRANTED) {
      BluetoothManager manager = getSystemService(BluetoothManager.class);
      if (manager != null && manager.getAdapter() != null && manager.getAdapter().isEnabled())
        scanNearby(manager.getAdapter());
    }
    if (code == NOTIFICATIONS && pendingTransfer != null) {
      Intent request = pendingTransfer;
      pendingTransfer = null;
      launchTransfer(request);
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
    if (stopNearbyScan != null) stopNearbyScan.run();
    releaseWeb();

    super.onDestroy();
  }
}
