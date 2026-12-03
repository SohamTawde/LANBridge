package dev.lanbridge.mobile;

import android.Manifest;
import android.app.Activity;
import android.bluetooth.BluetoothAdapter;
import android.bluetooth.BluetoothDevice;
import android.bluetooth.BluetoothManager;
import android.bluetooth.BluetoothServerSocket;
import android.bluetooth.BluetoothSocket;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.widget.TextView;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.TimeUnit;

public final class BluetoothReceiveActivity extends Activity {
  private static final UUID SERVICE = UUID.fromString("e122435a-9966-4b04-b7c1-35e191b61b70");
  private static final int PERMISSION = 1, SAVE = 2;
  private static final long LIMIT = 100L << 20;

  private TextView heading, status, badge;
  private ProgressBar progress;
  private Button retry;
  private volatile BluetoothServerSocket listener;
  private volatile BluetoothSocket connection;
  private volatile boolean closed;
  private CompletableFuture<Uri> destination;

  @Override
  protected void onCreate(Bundle state) {
    super.onCreate(state);
    ScrollView scroll = new ScrollView(this);
    scroll.setFillViewport(true);
    scroll.setBackgroundColor(0xff0a0a0c);
    LinearLayout panel = new LinearLayout(this);
    panel.setOrientation(LinearLayout.VERTICAL);
    panel.setPadding(dp(22), dp(18), dp(22), dp(28));
    scroll.addView(panel);

    Button close = button("‹   Bridge");
    close.setContentDescription("Back to Bridge");
    close.setOnClickListener(v -> finish());
    panel.addView(close, new LinearLayout.LayoutParams(-2, dp(46)));

    TextView title = text("Receive via Bluetooth", 30, 0xfff4f4f5, true);
    row(panel, title, 26, -2);

    LinearLayout card = new LinearLayout(this);
    card.setOrientation(LinearLayout.VERTICAL);
    card.setPadding(dp(20), dp(20), dp(20), dp(20));
    card.setBackground(surface(0xff15161a, 0xff282a31, 18));
    row(panel, card, 22, -2);

    badge = text("Starting", 13, 0xffc8c3fc, true);
    badge.setPadding(dp(11), dp(6), dp(11), dp(6));
    badge.setBackground(surface(0xff24213c, 0xff393354, 20));
    card.addView(badge, new LinearLayout.LayoutParams(-2, -2));
    heading = text("Preparing Bluetooth", 23, 0xfff4f4f5, true);
    row(card, heading, 18, -2);
    status = text("", 15, 0xffb7b8c1, false);
    status.setLineSpacing(dp(3), 1);
    status.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
    row(card, status, 7, -2);

    progress = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
    progress.setMax(100);
    progress.setProgressTintList(android.content.res.ColorStateList.valueOf(0xffaaa0fb));
    progress.setVisibility(View.GONE);
    row(card, progress, 18, 10);

    retry = button("Receive another file");
    retry.setVisibility(View.GONE);
    retry.setOnClickListener(v -> startReceiving());
    row(card, retry, 16, 48);

    TextView from = text("On your Windows PC", 15, 0xfff4f4f5, true);
    row(panel, from, 25, -2);
    TextView guide = text("Open LANBridge → Transfers → Bluetooth files, then select this phone.", 15, 0xffb7b8c1, false);
    guide.setLineSpacing(dp(3), 1);
    row(panel, guide, 6, -2);
    setContentView(scroll);
    if (Build.VERSION.SDK_INT >= 31
        && checkSelfPermission(Manifest.permission.BLUETOOTH_CONNECT) != PackageManager.PERMISSION_GRANTED) {
      requestPermissions(new String[]{Manifest.permission.BLUETOOTH_CONNECT}, PERMISSION);
    } else {
      startReceiving();
    }
  }

  private int dp(int value) {
    return Math.round(value * getResources().getDisplayMetrics().density);
  }

  private TextView text(String value, int size, int color, boolean bold) {
    TextView text = new TextView(this);
    text.setText(value);
    text.setTextSize(size);
    text.setTextColor(color);
    if (bold) text.setTypeface(Typeface.DEFAULT, Typeface.BOLD);
    return text;
  }

  private GradientDrawable surface(int color, int border, int radius) {
    GradientDrawable shape = new GradientDrawable();
    shape.setColor(color);
    shape.setCornerRadius(dp(radius));
    shape.setStroke(dp(1), border);
    return shape;
  }

  private Button button(String label) {
    Button button = new Button(this);
    button.setAllCaps(false);
    button.setText(label);
    button.setTextColor(0xfff4f4f5);
    button.setGravity(Gravity.CENTER);
    button.setPadding(dp(16), 0, dp(16), 0);
    button.setBackground(new android.graphics.drawable.RippleDrawable(
        android.content.res.ColorStateList.valueOf(0x309999aa),
        surface(0xff202127, 0xff30323b, 12), null));
    return button;
  }

  private void row(LinearLayout parent, View child, int margin, int height) {
    LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1, height < 0 ? height : dp(height));
    params.topMargin = dp(margin);
    parent.addView(child, params);
  }

  @Override
  public void onRequestPermissionsResult(int req, String[] names, int[] grants) {
    super.onRequestPermissionsResult(req, names, grants);
    if (req != PERMISSION) return;
    if (grants.length > 0 && grants[0] == PackageManager.PERMISSION_GRANTED) startReceiving();
    else showState("Permission needed", "Allow Nearby devices", "Enable Nearby devices for LANBridge in Android settings, then return to this screen.", -1, null);
  }

  private void startReceiving() {
    BluetoothManager manager = getSystemService(BluetoothManager.class);
    BluetoothAdapter adapter = manager == null ? null : manager.getAdapter();
    if (adapter == null || !adapter.isEnabled()) {
      showState("Bluetooth off", "Turn on Bluetooth", "Turn it on in Android settings, then tap Try again.", -1, "Try again");
      return;
    }
    showState("Waiting", "Ready to receive", "Keep this screen open while you send from your paired PC.", -1, null);
    new Thread(() -> receive(adapter), "lanbridge-bluetooth").start();
  }

  private void showState(String state, String title, String detail, int percent, String action) {
    runOnUiThread(() -> {
      if (closed) return;
      badge.setText(state);
      heading.setText(title);
      status.setText(detail);
      progress.setVisibility(percent < 0 ? View.GONE : View.VISIBLE);
      if (percent >= 0) progress.setProgress(percent);
      retry.setVisibility(action == null ? View.GONE : View.VISIBLE);
      if (action != null) retry.setText(action);
    });
  }

  private void receive(BluetoothAdapter adapter) {
    File temp = null;
    try (BluetoothServerSocket server = adapter.listenUsingRfcommWithServiceRecord("LANBridge", SERVICE)) {
      listener = server;
      if (closed) return;
      try (BluetoothSocket peer = server.accept(120000)) {
        connection = peer;
        if (closed) return;
        server.close();
        if (peer.getRemoteDevice().getBondState() != BluetoothDevice.BOND_BONDED) {
          throw new IOException("Device isn’t paired.");
        }
        try (DataInputStream in = new DataInputStream(peer.getInputStream());
             DataOutputStream out = new DataOutputStream(peer.getOutputStream())) {
          if (in.readInt() != 0x4c424231) throw new IOException("Unrecognized transfer.");
          int nameLength = in.readUnsignedShort();
          long size = in.readLong();
          if (nameLength < 1 || nameLength > 1024 || size < 0 || size > LIMIT)
            throw new IOException("Unsupported file size or name.");
          byte[] bytes = new byte[nameLength];
          in.readFully(bytes);
          String name = new String(bytes, StandardCharsets.UTF_8).replaceAll("[\\\\/\\p{Cntrl}]", "_");
          if (name.equals(".") || name.equals("..") || name.trim().isEmpty()) name = "LANBridge file";
          showState("Incoming file", "Choose where to save", name, -1, null);
          Uri uri = chooseDestination(name).get(75, TimeUnit.SECONDS);
          if (uri == null) {
            out.writeByte(0);
            showState("Declined", "File not received", name, -1, "Receive another file");
            return;
          }
          temp = File.createTempFile("lanbridge-bt-", ".part", getCacheDir());
          out.writeByte(1);
          out.flush();
          showState("Receiving", name, "0% received", 0, null);
          byte[] buffer = new byte[32768];
          try (FileOutputStream output = new FileOutputStream(temp)) {
            int lastPercent = 0;
            for (long remaining = size; remaining > 0;) {
              int count = in.read(buffer, 0, (int)Math.min(remaining, buffer.length));
              if (count < 0) throw new IOException("Transfer ended early.");
              output.write(buffer, 0, count);
              remaining -= count;
              int percent = (int)((size - remaining) * 100 / size);
              if (percent != lastPercent) {
                showState("Receiving", name, percent + "% received", percent, null);
                lastPercent = percent;
              }
            }
          }
          try (FileInputStream input = new FileInputStream(temp);
               OutputStream output = getContentResolver().openOutputStream(uri, "wt")) {
            if (output == null) throw new IOException("Could not open the save location.");
            int count;
            while ((count = input.read(buffer)) != -1) output.write(buffer, 0, count);
          }
          out.writeByte(1);
          out.flush();
          showState("Complete", "File saved", name, 100, "Receive another file");
        }
      }
    } catch (Exception e) {
      showState("Interrupted", "Transfer ended", "Check that both devices are paired and nearby.", -1, "Try again");
    } finally {
      if (temp != null) temp.delete();
    }
  }

  private CompletableFuture<Uri> chooseDestination(String name) {
    CompletableFuture<Uri> result = new CompletableFuture<>();
    runOnUiThread(() -> {
      if (closed) { result.complete(null); return; }
      destination = result;
      try {
        startActivityForResult(new Intent(Intent.ACTION_CREATE_DOCUMENT)
            .addCategory(Intent.CATEGORY_OPENABLE).setType("application/octet-stream")
            .putExtra(Intent.EXTRA_TITLE, name), SAVE);
      } catch (RuntimeException e) {
        result.complete(null);
      }
    });
    return result;
  }

  @Override
  protected void onActivityResult(int req, int result, Intent data) {
    super.onActivityResult(req, result, data);
    if (req == SAVE && destination != null) {
      destination.complete(result == RESULT_OK && data != null ? data.getData() : null);
      destination = null;
    }
  }

  @Override
  protected void onDestroy() {
    closed = true;
    if (destination != null) destination.complete(null);
    try { if (listener != null) listener.close(); } catch (IOException ignored) {}
    try { if (connection != null) connection.close(); } catch (IOException ignored) {}
    super.onDestroy();
  }
}
