package dev.lanbridge.mobile;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.Service;
import android.bluetooth.BluetoothManager;
import android.bluetooth.BluetoothSocket;
import android.content.Intent;
import android.database.Cursor;
import android.net.Uri;
import android.os.IBinder;
import android.os.PowerManager;
import android.provider.OpenableColumns;
import android.widget.Toast;
import java.io.*;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class TransferService extends Service {
  static final String UPLOAD = "upload", DOWNLOAD = "download", NEARBY = "nearby";
  static final UUID BLUETOOTH_SERVICE = UUID.fromString("e122435a-9966-4b04-b7c1-35e191b61b70");
  private static final String CHANNEL = "file_transfers";
  private static final int NOTICE = 17;
  private static final long WAKE_LIMIT = 30 * 60 * 1000L;
  private final ExecutorService worker = Executors.newSingleThreadExecutor();
  private volatile HttpURLConnection activeHttp;
  private volatile BluetoothSocket activeBluetooth;

  @Override
  public IBinder onBind(Intent intent) { return null; }

  @Override
  public void onCreate() {
    super.onCreate();
    getSystemService(NotificationManager.class).createNotificationChannel(
        new NotificationChannel(CHANNEL, "File transfers", NotificationManager.IMPORTANCE_LOW));
  }

  @Override
  public int onStartCommand(Intent intent, int flags, int startId) {
    if (intent == null) { stopSelf(startId); return START_NOT_STICKY; }
    startForeground(NOTICE, notification("Preparing transfer…", true));
    worker.execute(() -> {
      PowerManager manager = getSystemService(PowerManager.class);
      PowerManager.WakeLock awake = manager.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "LANBridge:FileTransfer");
      awake.acquire(WAKE_LIMIT);
      try {
        ArrayList<Uri> files = intent.getParcelableArrayListExtra("files");
        switch (intent.getAction()) {
          case UPLOAD:
            if (files == null || files.isEmpty()) throw new IOException();
            for (Uri file : files) upload(intent, file);
            result("Files sent");
            break;
          case DOWNLOAD:
            download(intent);
            result("File saved");
            break;
          case NEARBY:
            if (files == null || files.size() != 1) throw new IOException();
            nearby(intent.getStringExtra("device"), files.get(0));
            result("Nearby file sent");
            break;
          default:
            throw new IOException();
        }
      } catch (Exception e) {
        result("Transfer stopped. Open LANBridge to try again.");
      } finally {
        if (awake.isHeld()) awake.release();
        stopSelf(startId);
      }
    });
    return START_NOT_STICKY;
  }

  private Notification notification(String detail, boolean busy) {
    Notification.Builder notice = new Notification.Builder(this, CHANNEL)
        .setSmallIcon(busy ? android.R.drawable.stat_sys_upload : android.R.drawable.stat_sys_download_done)
        .setContentTitle("LANBridge").setContentText(detail).setOnlyAlertOnce(true).setOngoing(busy);
    if (busy) notice.setProgress(0, 0, true);
    return notice.build();
  }

  private void update(String detail) {
    getSystemService(NotificationManager.class).notify(NOTICE, notification(detail, true));
  }

  private void result(String detail) {
    new android.os.Handler(getMainLooper()).post(() -> Toast.makeText(this, detail, Toast.LENGTH_LONG).show());
    getSystemService(NotificationManager.class).notify(NOTICE + 1, notification(detail, false));
  }

  private static void copy(InputStream in, OutputStream out) throws IOException {
    byte[] buffer = new byte[65536];
    int read;
    while ((read = in.read(buffer)) != -1) out.write(buffer, 0, read);
  }

  private String fileName(Uri uri) {
    try (Cursor cursor = getContentResolver().query(uri, new String[]{OpenableColumns.DISPLAY_NAME}, null, null, null)) {
      if (cursor != null && cursor.moveToFirst()) {
        String name = cursor.getString(0);
        if (name != null && !name.trim().isEmpty())
          return name.replaceAll("[\\\\/\\p{Cntrl}]", "_");
      }
    }
    return "LANBridge file";
  }

  private File stage(Uri uri) throws IOException {
    File file = File.createTempFile("outgoing-", ".part", getCacheDir());
    boolean complete = false;
    try {
      try (InputStream in = getContentResolver().openInputStream(uri);
           OutputStream out = new FileOutputStream(file)) {
        if (in == null) throw new IOException();
        copy(in, out);
      }
      complete = true;
      return file;
    } finally {
      if (!complete) file.delete();
    }
  }

  private HttpURLConnection connect(Intent request) throws IOException {
    HttpURLConnection socket = (HttpURLConnection) new URL(request.getStringExtra("url")).openConnection();
    socket.setInstanceFollowRedirects(false);
    socket.setConnectTimeout(10000);
    socket.setReadTimeout(90000);
    String cookie = request.getStringExtra("cookie");
    if (cookie != null) socket.setRequestProperty("Cookie", cookie);
    activeHttp = socket;
    return socket;
  }

  private void upload(Intent request, Uri uri) throws IOException {
    String name = fileName(uri).replace("\"", "_");
    update("Sending " + name);
    File file = stage(uri);
    try {
      String boundary = UUID.randomUUID().toString();
      byte[] start = ("--" + boundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\""
          + name + "\"\r\nContent-Type: application/octet-stream\r\n\r\n").getBytes(StandardCharsets.UTF_8);
      byte[] end = ("\r\n--" + boundary + "--\r\n").getBytes(StandardCharsets.US_ASCII);
      HttpURLConnection socket = connect(request);
      try {
        socket.setRequestMethod("POST");
        socket.setDoOutput(true);
        socket.setRequestProperty("Origin", request.getStringExtra("origin"));
        socket.setRequestProperty("X-File-Size", Long.toString(file.length()));
        socket.setRequestProperty("Content-Type", "multipart/form-data; boundary=" + boundary);
        socket.setFixedLengthStreamingMode(start.length + file.length() + end.length);
        try (InputStream input = new FileInputStream(file); OutputStream output = socket.getOutputStream()) {
          output.write(start);
          copy(input, output);
          output.write(end);
        }
        if (socket.getResponseCode() != 201) throw new IOException();
      } finally {
        socket.disconnect();
        activeHttp = null;
      }
    } finally {
      file.delete();
    }
  }

  private void download(Intent request) throws IOException {
    update("Receiving file…");
    Uri uri = request.getParcelableExtra("destination");
    HttpURLConnection socket = connect(request);
    File temp = null;
    try {
      if (socket.getResponseCode() != 200) throw new IOException();
      temp = File.createTempFile("incoming-", ".part", getCacheDir());
      try (InputStream in = socket.getInputStream(); OutputStream out = new FileOutputStream(temp)) {
        copy(in, out);
      }
      if (socket.getContentLengthLong() >= 0 && socket.getContentLengthLong() != temp.length())
        throw new IOException("Incomplete download");
      try (InputStream in = new FileInputStream(temp); OutputStream out = getContentResolver().openOutputStream(uri, "wt")) {
        if (out == null) throw new IOException();
        copy(in, out);
      }
    } finally {
      if (temp != null) temp.delete();
      socket.disconnect();
      activeHttp = null;
    }
  }

  private void nearby(String address, Uri uri) throws IOException {
    String name = fileName(uri);
    byte[] label = name.getBytes(StandardCharsets.UTF_8);
    update("Sending " + name + " via Bluetooth");
    File file = stage(uri);
    try {
      if (label.length > 1024 || file.length() > 100L << 20) throw new IOException();
      BluetoothManager manager = getSystemService(BluetoothManager.class);
      try (BluetoothSocket socket = manager.getAdapter().getRemoteDevice(address)
          .createRfcommSocketToServiceRecord(BLUETOOTH_SERVICE)) {
        activeBluetooth = socket;
        socket.connect();
        DataOutputStream out = new DataOutputStream(socket.getOutputStream());
        DataInputStream in = new DataInputStream(socket.getInputStream());
        out.writeInt(0x4c424231);
        out.writeShort(label.length);
        out.writeLong(file.length());
        out.write(label);
        out.flush();
        if (in.read() != 1) throw new IOException("Declined");
        try (InputStream input = new FileInputStream(file)) { copy(input, out); }
        out.flush();
        if (in.read() != 1) throw new IOException("Not saved");
      } finally {
        activeBluetooth = null;
      }
    } finally {
      file.delete();
    }
  }

  @Override
  public void onTimeout(int startId, int fgsType) { stopSelf(); }

  @Override
  public void onDestroy() {
    worker.shutdownNow();
    if (activeHttp != null) activeHttp.disconnect();
    try { if (activeBluetooth != null) activeBluetooth.close(); } catch (IOException ignored) {}
    super.onDestroy();
  }
}
