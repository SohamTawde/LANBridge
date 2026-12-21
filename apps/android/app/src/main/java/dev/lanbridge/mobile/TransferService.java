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
import java.util.LinkedHashMap;
import org.json.JSONArray;
import org.json.JSONObject;
import org.json.JSONException;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class TransferService extends Service {
  static final String CHANGED = "dev.lanbridge.mobile.TRANSFER_CHANGED";
  private static final LinkedHashMap<String, JSONObject> uploads = new LinkedHashMap<>();
  static synchronized JSONArray uploadSnapshot() {
    return new JSONArray(uploads.values());
  }
  static synchronized void clearFinished() {
    uploads.values().removeIf(row -> !row.optBoolean("active"));
  }

  // Sample on the worker so estimates continue while the WebView is asleep.
  private static final class Rate {
    private long lastTime = -1, lastBytes;
    private double perSecond;

    String describe(String action, long bytes, long size, long now) {
      if (lastTime >= 0 && now > lastTime) {
        double sample = 1000.0 * (bytes - lastBytes) / (now - lastTime);
        perSecond = perSecond == 0 ? sample : perSecond * .7 + sample * .3;
      }
      lastTime = now;
      lastBytes = bytes;
      if (perSecond <= 0 || bytes >= size) return action;
      long seconds = (long)Math.ceil((size - bytes) / perSecond);
      String remaining = seconds < 60 ? seconds + "s" : seconds < 3600
          ? seconds / 60 + "m " + seconds % 60 + "s" : seconds / 3600 + "h " + seconds / 60 % 60 + "m";
      String speed = perSecond < 1048576 ? Math.max(1, Math.round(perSecond / 1024)) + " KiB/s"
          : String.format(java.util.Locale.ROOT, "%.1f MiB/s", perSecond / 1048576);
      return action + " · " + speed + " · ~" + remaining + " left";
    }
  }

  static final String UPLOAD = "upload", DOWNLOAD = "download", NEARBY = "nearby";
  static final UUID BLUETOOTH_SERVICE = UUID.fromString("e122435a-9966-4b04-b7c1-35e191b61b70");
  private static final String CHANNEL = "file_transfers";
  private static final int NOTICE = 17;
  private static final long WAKE_LIMIT = 30 * 60 * 1000L;
  private final ExecutorService worker = Executors.newSingleThreadExecutor();
  private boolean foreground;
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
    if (!foreground) {
      startForeground(NOTICE, notification("Transfer queued", true));
      foreground = true;
    }
    worker.execute(() -> {
      PowerManager manager = getSystemService(PowerManager.class);
      PowerManager.WakeLock awake = manager.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "LANBridge:FileTransfer");
      awake.acquire(WAKE_LIMIT);
      try {
        ArrayList<Uri> files = intent.getParcelableArrayListExtra("files");
        switch (intent.getAction()) {
          case UPLOAD:
            if (files == null || files.isEmpty()) throw new IOException();
            for (Uri file : files) uploadWithStatus(intent, file);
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

  private void update(String detail) { update(detail, -1); }

  private void update(String detail, int percent) {
    Notification.Builder notice = new Notification.Builder(this, CHANNEL)
        .setSmallIcon(android.R.drawable.stat_sys_upload).setContentTitle("LANBridge")
        .setContentText(detail).setOnlyAlertOnce(true).setOngoing(true);
    notice.setProgress(100, Math.max(0, percent), percent < 0);
    getSystemService(NotificationManager.class).notify(NOTICE, notice.build());
  }

  private void uploadStatus(String id, String name, String detail, int percent, boolean active) {
    synchronized (TransferService.class) {
      try {
        JSONObject row = new JSONObject().put("id", id).put("name", name)
            .put("detail", detail).put("percent", percent).put("active", active);
        uploads.put(id, row);
        if (uploads.size() > 30) uploads.remove(uploads.keySet().iterator().next());
      } catch (JSONException e) { throw new IllegalStateException(e); }
    }
    sendBroadcast(new Intent(CHANGED).setPackage(getPackageName()), getPackageName() + ".TRANSFER_STATUS");
    if (active) update(detail + " · " + name, percent);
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
    URL endpoint = new URL(request.getStringExtra("url"));
    if (!"https".equals(endpoint.getProtocol())) throw new IOException("HTTPS required");
    javax.net.ssl.HttpsURLConnection socket = (javax.net.ssl.HttpsURLConnection) endpoint.openConnection();
    socket.setSSLSocketFactory(new DesktopLink.Pin(request.getStringExtra("pin")).factory());
    socket.setInstanceFollowRedirects(false);
    socket.setConnectTimeout(10000);
    socket.setReadTimeout(90000);
    String cookie = request.getStringExtra("cookie");
    if (cookie != null) socket.setRequestProperty("Cookie", cookie);
    activeHttp = socket;
    return socket;
  }

  private long declaredSize(Uri uri) {
    try (Cursor cursor = getContentResolver().query(uri, new String[]{OpenableColumns.SIZE}, null, null, null)) {
      if (cursor != null && cursor.moveToFirst() && !cursor.isNull(0)) return cursor.getLong(0);
    }
    return -1;
  }

  private void uploadWithStatus(Intent request, Uri uri) throws IOException {
    String id = UUID.randomUUID().toString();
    String name = "File";
    try {
      uploadStatus(id, name, "Opening file", -1, true);
      name = fileName(uri).replace('"', '_');
      upload(request, uri, id, name);
      uploadStatus(id, name, "Sent", 100, false);
    } catch (Exception e) {
      String detail = e.getMessage();
      uploadStatus(id, name, detail == null ? "Couldn’t send file" : detail, -1, false);
      throw e;
    }
  }

  private void upload(Intent request, Uri uri, String id, String name) throws IOException {
    long size = declaredSize(uri);
    File cached = null;
    try {
      if (size < 0) {
        uploadStatus(id, name, "Reading file to determine its size", -1, true);
        cached = stage(uri);
        size = cached.length();
      }
      if (size > 1L << 40) throw new IOException("File is over the 1 TiB limit");
      String boundary = UUID.randomUUID().toString();
      byte[] start = ("--" + boundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\""
          + name + "\"\r\nContent-Type: application/octet-stream\r\n\r\n").getBytes(StandardCharsets.UTF_8);
      byte[] end = ("\r\n--" + boundary + "--\r\n").getBytes(StandardCharsets.US_ASCII);
      HttpURLConnection socket = connect(request);
      try {
        socket.setRequestMethod("POST");
        socket.setDoOutput(true);
        socket.setRequestProperty("Origin", request.getStringExtra("origin"));
        socket.setRequestProperty("X-File-Size", Long.toString(size));
        socket.setRequestProperty("Content-Type", "multipart/form-data; boundary=" + boundary);
        socket.setFixedLengthStreamingMode(start.length + size + end.length);
        uploadStatus(id, name, "Sending… Check the PC for an approval prompt", 0, true);
        try (InputStream input = cached == null ? getContentResolver().openInputStream(uri) : new FileInputStream(cached);
             OutputStream output = socket.getOutputStream()) {
          if (input == null) throw new IOException("Couldn’t open the selected file");
          output.write(start);
          byte[] buffer = new byte[65536];
          long sent = 0;
          long lastUpdate = 0;
          Rate rate = new Rate();
          int count;
          while ((count = input.read(buffer)) != -1) {
            if (count > size - sent) throw new IOException("File changed while sending");
            output.write(buffer, 0, count);
            sent += count;
            long now = android.os.SystemClock.elapsedRealtime();
            if (now - lastUpdate >= 300 && size > 0) {
              uploadStatus(id, name, rate.describe("Sending", sent, size, now), (int)Math.min(99, 100 * sent / size), true);
              lastUpdate = now;
            }
          }
          if (sent != size) throw new IOException("File size changed while sending");
          output.write(end);
        } catch (IOException writeError) {
          // The desktop can reject an upload before the whole request body is sent.
          try { checkUploadResponse(socket); } catch (IOException responseError) {
            if (responseError instanceof UploadRejected) throw responseError;
          }
          throw writeError;
        }
        uploadStatus(id, name, "Waiting for the PC to finish saving", 99, true);
        checkUploadResponse(socket);
      } finally {
        socket.disconnect();
        activeHttp = null;
      }
    } finally {
      if (cached != null) cached.delete();
    }
  }

  private static void checkUploadResponse(HttpURLConnection socket) throws IOException {
    int status = socket.getResponseCode();
    if (status == 201) return;
    if (status == 401) throw new UploadRejected("Pair with the PC again");
    if (status == 403) throw new UploadRejected("The PC declined the file or approval expired");
    throw new UploadRejected("The PC could not save the file (HTTP " + status + ")");
  }

  private static final class UploadRejected extends IOException {
    UploadRejected(String message) { super(message); }
  }

  private void download(Intent request) throws IOException {
    Uri uri = request.getParcelableExtra("destination");
    String id = UUID.randomUUID().toString();
    String name = fileName(uri);
    uploadStatus(id, name, "Connecting to PC", -1, true);
    HttpURLConnection socket = null;
    File temp = null;
    try {
      socket = connect(request);
      if (socket.getResponseCode() != 200) throw new IOException();
      long size = socket.getContentLengthLong();
      uploadStatus(id, name, "Receiving", size < 0 ? -1 : 0, true);
      temp = File.createTempFile("incoming-", ".part", getCacheDir());
      try (InputStream in = socket.getInputStream(); OutputStream out = new FileOutputStream(temp)) {
        byte[] buffer = new byte[65536];
        long received = 0, lastUpdate = 0;
        Rate rate = new Rate();
        int count;
        while ((count = in.read(buffer)) != -1) {
          out.write(buffer, 0, count);
          received += count;
          long now = android.os.SystemClock.elapsedRealtime();
          if (now - lastUpdate >= 300 && size > 0) {
            uploadStatus(id, name, rate.describe("Receiving", received, size, now), (int)Math.min(99, 100 * received / size), true);
            lastUpdate = now;
          }
        }
      }
      if (size >= 0 && size != temp.length())
        throw new IOException("Incomplete download");
      uploadStatus(id, name, "Saving on phone", 99, true);
      try (InputStream in = new FileInputStream(temp); OutputStream out = getContentResolver().openOutputStream(uri, "wt")) {
        if (out == null) throw new IOException();
        copy(in, out);
      }
      uploadStatus(id, name, "Saved", 100, false);
    } catch (Exception e) {
      uploadStatus(id, name, "Couldn’t receive file", -1, false);
      throw e;
    } finally {
      if (temp != null) temp.delete();
      if (socket != null) socket.disconnect();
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
