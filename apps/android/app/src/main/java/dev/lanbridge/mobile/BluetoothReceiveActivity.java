package dev.lanbridge.mobile;

import android.Manifest;
import android.app.Activity;
import android.app.Dialog;
import android.os.PowerManager;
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

import java.util.concurrent.CompletableFuture;
import java.util.concurrent.TimeUnit;

public final class BluetoothReceiveActivity extends Activity {
  private static final int PERMISSION = 1, SAVE = 2, ADVERTISE = 3;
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
    PrismTheme.applyWindow(this);
    ScrollView scroll = new ScrollView(this);
    scroll.setFillViewport(true);
    scroll.setBackgroundColor(color(0xfffbf8f4, 0xff14101d));
    LinearLayout panel = new LinearLayout(this);
    panel.setOrientation(LinearLayout.VERTICAL);
    panel.setPadding(dp(22), dp(18), dp(22), dp(28));
    scroll.addView(panel);

    Button close = button("‹   Bridge");
    close.setContentDescription("Back to Bridge");
    close.setOnClickListener(v -> finish());
    panel.addView(close, new LinearLayout.LayoutParams(-2, dp(46)));

    TextView title = text("Receive via Bluetooth", 30, color(0xff211345, 0xfff8f2fc), true);
    row(panel, title, 26, -2);

    LinearLayout card = new LinearLayout(this);
    card.setOrientation(LinearLayout.VERTICAL);
    card.setPadding(dp(20), dp(20), dp(20), dp(20));
    card.setBackground(surface(color(0xfffffdfa, 0xff1b1527), color(0xffded3e6, 0xff49365e), 18));
    row(panel, card, 22, -2);

    badge = text("Starting", 13, color(0xff412497, 0xffbff3de), true);
    badge.setPadding(dp(11), dp(6), dp(11), dp(6));
    badge.setBackground(surface(color(0xffe8dbff, 0xff23483e), color(0xffd4bfee, 0xff527965), 20));
    card.addView(badge, new LinearLayout.LayoutParams(-2, -2));
    heading = text("Preparing Bluetooth", 23, color(0xff211345, 0xfff8f2fc), true);
    row(card, heading, 18, -2);
    status = text("", 15, color(0xff524466, 0xffd2c3df), false);
    status.setLineSpacing(dp(3), 1);
    status.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
    row(card, status, 7, -2);

    progress = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
    progress.setMax(100);
    progress.setProgressTintList(android.content.res.ColorStateList.valueOf(color(0xff6037ec, 0xffa587ff)));
    progress.setVisibility(View.GONE);
    row(card, progress, 18, 10);

    retry = button("Receive another file");
    retry.setVisibility(View.GONE);
    retry.setOnClickListener(v -> startReceiving());
    row(card, retry, 16, 48);

    TextView from = text("On the sending device", 15, color(0xff211345, 0xfff8f2fc), true);
    row(panel, from, 25, -2);
    TextView guide = text("On Android, choose Send to a nearby phone. On Windows, use Transfers → Bluetooth files.", 15, color(0xff524466, 0xffd2c3df), false);
    guide.setLineSpacing(dp(3), 1);
    row(panel, guide, 6, -2);
    Button visible = button("Make this phone visible");
    visible.setOnClickListener(v -> makeDiscoverable());
    row(panel, visible, 16, 48);
    setContentView(scroll);
    if (Build.VERSION.SDK_INT >= 31
        && checkSelfPermission(Manifest.permission.BLUETOOTH_CONNECT) != PackageManager.PERMISSION_GRANTED) {
      requestPermissions(new String[]{Manifest.permission.BLUETOOTH_CONNECT}, PERMISSION);
    } else {
      startReceiving();
    }
  }

  private void makeDiscoverable() {
    if (Build.VERSION.SDK_INT >= 31
        && checkSelfPermission(Manifest.permission.BLUETOOTH_ADVERTISE) != PackageManager.PERMISSION_GRANTED) {
      requestPermissions(new String[]{Manifest.permission.BLUETOOTH_ADVERTISE}, ADVERTISE);
      return;
    }
    try {
      startActivity(new Intent(BluetoothAdapter.ACTION_REQUEST_DISCOVERABLE)
          .putExtra(BluetoothAdapter.EXTRA_DISCOVERABLE_DURATION, 120));
    } catch (RuntimeException e) {
      android.widget.Toast.makeText(this, "Bluetooth visibility is unavailable.", android.widget.Toast.LENGTH_LONG).show();
    }
  }

  private int color(int light, int dark) {
    return PrismTheme.color(this, light, dark);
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
    button.setTextColor(color(0xff211345, 0xfff8f2fc));
    button.setGravity(Gravity.CENTER);
    button.setPadding(dp(16), 0, dp(16), 0);
    button.setBackground(new android.graphics.drawable.RippleDrawable(
        android.content.res.ColorStateList.valueOf(0x309999aa),
        surface(color(0xffe8dbff, 0xff23483e), color(0xffd4bfee, 0xff527965), 12), null));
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
    if (req == ADVERTISE && grants.length > 0 && grants[0] == PackageManager.PERMISSION_GRANTED) {
      makeDiscoverable();
      return;
    }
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
    showState("Waiting", "Ready to receive", "Keep this screen open while you send from your paired device.", -1, null);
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
    PowerManager.WakeLock awake = getSystemService(PowerManager.class)
        .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "LANBridge:BluetoothReceive");
    try (BluetoothServerSocket server = adapter.listenUsingRfcommWithServiceRecord("LANBridge", TransferService.BLUETOOTH_SERVICE)) {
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
          Uri uri = chooseDestination(name, size).get(75, TimeUnit.SECONDS);
          if (uri == null) {
            out.writeByte(0);
            showState("Declined", "File not received", name, -1, "Receive another file");
            return;
          }
          awake.acquire(30 * 60 * 1000L);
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
    } catch (SecurityException denied) {
      showState("Permission needed", "Transfer interrupted", "Check nearby devices and file access.", -1, "Try again");
    } catch (Exception e) {
      showState("Interrupted", "Transfer ended", "Check that both devices are paired and nearby.", -1, "Try again");
    } finally {
      if (temp != null) temp.delete();
      if (awake.isHeld()) awake.release();
    }
  }

  private CompletableFuture<Uri> chooseDestination(String name, long size) {
    CompletableFuture<Uri> result = new CompletableFuture<>();
    runOnUiThread(() -> {
      if (closed) { result.complete(null); return; }
      LinearLayout card = new LinearLayout(this);
      card.setOrientation(LinearLayout.VERTICAL);
      card.setPadding(dp(20), dp(20), dp(20), dp(20));
      card.setBackground(surface(color(0xfffffdfa, 0xff1b1527), color(0xffded3e6, 0xff49365e), 18));
      int ink = color(0xff211345, 0xfff8f2fc);
      row(card, text("Incoming Bluetooth file", 22, ink, true), 0, -2);
      row(card, text(name, 17, ink, true), 12, -2);
      row(card, text(android.text.format.Formatter.formatShortFileSize(this, size), 14, ink, false), 5, -2);
      LinearLayout actions = new LinearLayout(this);
      actions.setGravity(Gravity.END);
      Button decline = button("Decline");
      Button accept = button("Accept");
      actions.addView(decline);
      actions.addView(accept);
      row(card, actions, 16, -2);
      Dialog offer = new Dialog(this);
      offer.requestWindowFeature(android.view.Window.FEATURE_NO_TITLE);
      offer.setContentView(card);
      offer.setOnCancelListener(dialog -> result.complete(null));
      decline.setOnClickListener(v -> closeOffer(offer, card, actions, () -> result.complete(null)));
      accept.setOnClickListener(v -> closeOffer(offer, card, actions, () -> {
        if (closed || result.isDone()) return;
        destination = result;
        try {
          startActivityForResult(new Intent(Intent.ACTION_CREATE_DOCUMENT)
              .addCategory(Intent.CATEGORY_OPENABLE).setType("application/octet-stream")
              .putExtra(Intent.EXTRA_TITLE, name), SAVE);
        } catch (RuntimeException e) {
          result.complete(null);
        }
      }));
      offer.show();
      if (offer.getWindow() != null) {
        offer.getWindow().setBackgroundDrawableResource(android.R.color.transparent);
        offer.getWindow().setLayout(Math.min(dp(420), getResources().getDisplayMetrics().widthPixels - dp(32)), -2);
      }
      card.setAlpha(0);
      card.setTranslationY(dp(12));
      card.animate().alpha(1).translationY(0).setDuration(220).start();
      card.postDelayed(() -> {
        if (!result.isDone() && offer.isShowing()) {
          offer.dismiss();
          result.complete(null);
        }
      }, 72000);
    });
    return result;
  }

  private void closeOffer(Dialog offer, View card, LinearLayout actions, Runnable completion) {
    for (int i = 0; i < actions.getChildCount(); i++) actions.getChildAt(i).setEnabled(false);
    card.animate().alpha(0).translationY(dp(8)).setDuration(150).withEndAction(() -> {
      offer.dismiss();
      completion.run();
    }).start();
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
