package dev.deckmon;

import android.app.AlarmManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.pm.ServiceInfo;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.PowerManager;
import android.os.SystemClock;
import android.provider.Settings;
import android.util.Base64;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.IOException;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.Map;

public class DeckService extends Service implements Link.Listener {
    static final int BEACON_PORT = 47800;
    static final int AGENT_PORT = 47801;
    static final String CH_STATUS = "status", CH_WAKE = "wake", CH_BATT = "battery";
    static final int NOTIF_STATUS = 1, NOTIF_WAKE = 2, NOTIF_BATT = 3;
    static final long PROBE_MS = 5 * 60_000, LINK_GRACE = 12_000, ART_RETRY = 5000, BATTERY_POLL = 15_000;

    static DeckService instance;

    final Handler main = new Handler(Looper.getMainLooper());
    final Map<String, Link> links = new LinkedHashMap<>();
    volatile boolean running;
    private DatagramSocket udp;
    private PowerManager.WakeLock cpuLock;
    private WifiManager.WifiLock wifiLock;
    private WifiManager.MulticastLock mcLock;
    private SharedPreferences prefs;
    private NotificationManager nm;

    static void start(Context c) {
        Intent i = new Intent(c, DeckService.class);
        if (Build.VERSION.SDK_INT >= 26) c.startForegroundService(i);
        else c.startService(i);
    }

    @Override
    public void onCreate() {
        super.onCreate();
        instance = this;
        prefs = getSharedPreferences("deckmon", MODE_PRIVATE);
        Hub.primary = prefs.getString("primary", "");
        nm = getSystemService(NotificationManager.class);
        NotificationChannel st = new NotificationChannel(CH_STATUS, "Connection status", NotificationManager.IMPORTANCE_MIN);
        st.setShowBadge(false);
        st.setSound(null, null);
        st.enableVibration(false);
        nm.createNotificationChannel(st);
        NotificationChannel wk = new NotificationChannel(CH_WAKE, "Wake the dashboard", NotificationManager.IMPORTANCE_HIGH);
        wk.setSound(null, null);
        wk.enableVibration(false);
        wk.enableLights(false);
        wk.setBypassDnd(true);
        nm.createNotificationChannel(wk);
        NotificationChannel bt = new NotificationChannel(CH_BATT, "Charge reminders", NotificationManager.IMPORTANCE_LOW);
        bt.setSound(null, null);
        bt.enableVibration(false);
        bt.enableLights(false);
        nm.createNotificationChannel(bt);
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(NOTIF_STATUS, statusNotif(), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
        } else {
            startForeground(NOTIF_STATUS, statusNotif());
        }

        PowerManager pm = getSystemService(PowerManager.class);
        cpuLock = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "deckmon:link");
        cpuLock.setReferenceCounted(false);
        burst = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "deckmon:connect");
        burst.setReferenceCounted(false);
        WifiManager wm = (WifiManager) getApplicationContext().getSystemService(Context.WIFI_SERVICE);
        int mode = Build.VERSION.SDK_INT >= 29 ? WifiManager.WIFI_MODE_FULL_LOW_LATENCY : WifiManager.WIFI_MODE_FULL_HIGH_PERF;
        wifiLock = wm.createWifiLock(mode, "deckmon:wifi");
        wifiLock.setReferenceCounted(false);
        mcLock = wm.createMulticastLock("deckmon:beacon");
        mcLock.setReferenceCounted(false);
        mcLock.acquire();

        Battery.load(prefs);
        Battery.setActive(false);
        registerReceiver(battery, new IntentFilter(Intent.ACTION_BATTERY_CHANGED));

        running = true;
        loadLinks();
        new Thread(this::udpLoop, "deckmon-beacon").start();
        burst.acquire(15_000);
        main.postDelayed(this::updatePower, 15_000);
    }

    private PowerManager.WakeLock burst;
    private boolean awake;
    private volatile boolean online;
    private Speaker speaker;

    static boolean anyOnline() {
        for (Host h : Hub.hosts.values()) if (h.online) return true;
        return false;
    }

    void updatePower() {
        boolean want = anyOnline();
        if (want == awake) {
            if (!want) scheduleProbe();
            return;
        }
        awake = want;
        online = want;
        Battery.setActive(want);
        if (want) {
            cpuLock.acquire();
            wifiLock.acquire();
            cancelProbe();
            main.post(batteryPoll);
        } else {
            main.removeCallbacks(batteryPoll);
            if (cpuLock.isHeld()) cpuLock.release();
            if (wifiLock.isHeld()) wifiLock.release();
            scheduleProbe();
        }
    }

    private final Runnable batteryPoll = new Runnable() {
        @Override
        public void run() {
            Battery.sample(DeckService.this, prefs);
            main.postDelayed(this, BATTERY_POLL);
        }
    };

    private PendingIntent probeIntent() {
        Intent i = new Intent(this, ProbeReceiver.class);
        return PendingIntent.getBroadcast(this, 7, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private void scheduleProbe() {
        AlarmManager am = getSystemService(AlarmManager.class);
        am.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP,
                SystemClock.elapsedRealtime() + PROBE_MS, probeIntent());
    }

    private void cancelProbe() {
        getSystemService(AlarmManager.class).cancel(probeIntent());
    }

    void probe() {
        if (awake) return;
        burst.acquire(10_000);
        for (Link e : links.values()) e.kick();
        main.postDelayed(this::updatePower, 10_000);
    }

    private boolean lowSent, critSent;

    private final BroadcastReceiver battery = new BroadcastReceiver() {
        @Override public void onReceive(Context c, Intent i) {
            if (!Battery.update(c, i, prefs)) return;
            if (Battery.plugged) {
                lowSent = critSent = false;
                nm.cancel(NOTIF_BATT);
            } else if (Battery.level <= Battery.CRITICAL && !critSent) {
                critSent = lowSent = true;
                chargeReminder(true);
            } else if (Battery.level <= Battery.LOW && !lowSent) {
                lowSent = true;
                chargeReminder(false);
            }
            Hub.changed();
        }
    };

    private void chargeReminder(boolean critical) {
        String estimate = Battery.estimate();
        String text = Battery.level + "% left" + (estimate.isEmpty() ? "" : ", " + estimate);
        Notification n = new Notification.Builder(this, CH_BATT)
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle(critical ? "Plug in the dashboard now" : "Dashboard needs charging soon")
                .setContentText(text)
                .setCategory(Notification.CATEGORY_REMINDER)
                .setAutoCancel(true)
                .build();
        nm.notify(NOTIF_BATT, n);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        return START_STICKY;
    }

    @Override
    public void onDestroy() {
        running = false;
        if (udp != null) udp.close();
        for (Link e : links.values()) e.stop();
        stopSpeaker();
        if (cpuLock.isHeld()) cpuLock.release();
        if (wifiLock.isHeld()) wifiLock.release();
        if (burst.isHeld()) burst.release();
        mcLock.release();
        main.removeCallbacks(batteryPoll);
        try { unregisterReceiver(battery); } catch (Exception ignored) {}
        cancelProbe();
        instance = null;
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) { return null; }

    private void loadLinks() {
        try {
            JSONArray a = new JSONArray(prefs.getString("endpoints", "[]"));
            for (int i = 0; i < a.length(); i++) {
                JSONObject o = a.getJSONObject(i);
                addLink(o.getString("ip"), o.optInt("port", AGENT_PORT), o.optString("name", ""), false);
            }
        } catch (Exception ignored) {}
    }

    private void saveLinks() {
        JSONArray a = new JSONArray();
        try {
            for (Link e : links.values()) {
                JSONObject o = new JSONObject();
                o.put("ip", e.ip);
                o.put("port", e.port);
                o.put("name", e.name == null ? "" : e.name);
                a.put(o);
            }
        } catch (Exception ignored) {}
        prefs.edit().putString("endpoints", a.toString()).apply();
    }

    void addLink(String ip, int port, String name, boolean save) {
        String key = ip + ":" + port;
        Link e = links.get(key);
        if (e != null) return;
        e = new Link(ip, port, name, this);
        links.put(key, e);
        e.start();
        if (save) saveLinks();
        Hub.changed();
    }

    void forget(String hostName) {
        for (Link e : new ArrayList<>(links.values())) {
            if (hostName.equals(e.name) || hostName.equals(e.key)) {
                e.stop();
                links.remove(e.key);
            }
        }
        Hub.hosts.remove(hostName);
        if (hostName.equals(Hub.primary)) setPrimary("");
        saveLinks();
        updateStatus();
        Hub.changed();
    }

    void setPrimary(String name) {
        Hub.primary = name;
        prefs.edit().putString("primary", name).apply();
        Hub.changed();
    }

    private void onBeacon(String ip, int port, String name, boolean bye) {
        Host h = Hub.hosts.get(name);
        if (!bye && !awake) burst.acquire(10_000);
        if (bye) {
            if (h != null && h.online) hostDown(h);
            return;
        }
        Link e = links.get(ip + ":" + port);
        if (e != null) {
            if (h == null || !h.linked) e.kick();
            return;
        }
        for (Link old : new ArrayList<>(links.values())) {
            if (name.equals(old.name)) {
                if (h != null && h.linked) return;
                old.stop();
                links.remove(old.key);
            }
        }
        addLink(ip, port, name, true);
    }

    private Host hostOf(Link l) {
        for (Host h : Hub.hosts.values()) if (l.key.equals(h.endpoint)) return h;
        return null;
    }

    private void onFrame(Link l, Snap s, Media m) {
        if (links.get(l.key) != l) return;
        Host h = Hub.hosts.get(s.host);
        if (h == null) {
            h = new Host(s.host);
            Hub.hosts.put(s.host, h);
        }
        if (h.linked && !l.key.equals(h.endpoint)) return;
        if (!s.host.equals(l.name)) {
            l.name = s.host;
            saveLinks();
        }
        boolean was = h.online;
        h.endpoint = l.key;
        h.online = h.linked = true;
        h.push(s);
        setMedia(l, h, m);
        if (!was) hostUp(h);
        Hub.changed();
    }

    private void onMedia(Link l, Media m) {
        Host h = hostOf(l);
        if (h == null) return;
        setMedia(l, h, m);
        Hub.changed();
    }

    private void setMedia(Link l, Host h, Media m) {
        h.setMedia(m);
        if (m == null || m.artId.isEmpty() || m.artId.equals(h.artId)) return;
        long now = SystemClock.uptimeMillis();
        if (m.artId.equals(h.artRequested) && now - h.artRequestedAt < ART_RETRY) return;
        h.artRequested = m.artId;
        h.artRequestedAt = now;
        l.send("{\"cmd\":\"art\",\"id\":\"" + m.artId + "\"}");
    }

    private void onArt(Link l, String id, Bitmap bmp, Cover cover) {
        Host h = hostOf(l);
        if (h == null) return;
        h.art = bmp;
        h.artId = id;
        h.cover = cover;
        Hub.changed();
    }

    private void onAudio(Link l, boolean ready, boolean stream, boolean selected) {
        Host h = hostOf(l);
        if (h == null) return;
        h.audioReady = ready;
        h.audioStream = stream;
        h.speaker.actual(selected ? "on" : "off");
        boolean here = speaker != null && speaker.key.equals(l.key);
        if (stream && !here) {
            stopSpeaker();
            speaker = new Speaker(l.ip, l.port, l.key);
        } else if (!stream && here) {
            stopSpeaker();
        }
        Hub.changed();
    }

    private void stopSpeaker() {
        if (speaker != null) speaker.stop();
        speaker = null;
    }

    void command(Host h, String cmd) {
        Link l = h.endpoint == null ? null : links.get(h.endpoint);
        if (l != null) l.send("{\"cmd\":\"" + cmd + "\"}");
    }

    private void hostUp(Host h) {
        updatePower();
        if (Hub.primary.isEmpty()) setPrimary(h.name);
        updateStatus();
        if (h.name.equals(Hub.primary)) wakeDashboard(h.name);
    }

    private void hostDown(Host h) {
        h.online = h.linked = false;
        h.audioReady = h.audioStream = false;
        if (speaker != null && speaker.key.equals(h.endpoint)) stopSpeaker();
        updatePower();
        updateStatus();
        if (h.name.equals(Hub.primary) && DashboardActivity.current != null) {
            DashboardActivity.current.primaryLost();
        }
        Hub.changed();
    }

    void wakeDashboard(String name) {
        if (DashboardActivity.visible) return;
        Intent i = new Intent(this, DashboardActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);

        PowerManager pm = getSystemService(PowerManager.class);
        @SuppressWarnings("deprecation")
        PowerManager.WakeLock wl = pm.newWakeLock(PowerManager.FULL_WAKE_LOCK | PowerManager.ACQUIRE_CAUSES_WAKEUP, "deckmon:wake");
        wl.acquire(4000);

        if (Settings.canDrawOverlays(this)) {
            try { startActivity(i); } catch (Exception ignored) {}
        }
        PendingIntent pi = PendingIntent.getActivity(this, 1, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Notification n = new Notification.Builder(this, CH_WAKE)
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle(name + " is online")
                .setContentText("Opening the dashboard")
                .setCategory(Notification.CATEGORY_ALARM)
                .setFullScreenIntent(pi, true)
                .setContentIntent(pi)
                .setAutoCancel(true)
                .setTimeoutAfter(15000)
                .build();
        nm.notify(NOTIF_WAKE, n);
    }

    private Notification statusNotif() {
        StringBuilder sb = new StringBuilder();
        for (Host h : Hub.hosts.values()) {
            if (sb.length() > 0) sb.append(", ");
            sb.append(h.name).append(h.online ? " online" : " offline");
        }
        if (sb.length() == 0) sb.append("Looking for computers on this network");
        PendingIntent pi = PendingIntent.getActivity(this, 0, new Intent(this, SetupActivity.class), PendingIntent.FLAG_IMMUTABLE);
        return new Notification.Builder(this, CH_STATUS)
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle("deckmon")
                .setContentText(sb)
                .setContentIntent(pi)
                .setOngoing(true)
                .build();
    }

    private void updateStatus() {
        nm.notify(NOTIF_STATUS, statusNotif());
    }

    private void udpLoop() {
        byte[] buf = new byte[512];
        while (running) {
            try (DatagramSocket s = new DatagramSocket(null)) {
                s.setReuseAddress(true);
                s.setBroadcast(true);
                s.bind(new InetSocketAddress(BEACON_PORT));
                udp = s;
                DatagramPacket p = new DatagramPacket(buf, buf.length);
                while (running) {
                    p.setLength(buf.length);
                    s.receive(p);
                    String msg = new String(p.getData(), 0, p.getLength(), StandardCharsets.UTF_8).trim();
                    String[] parts = msg.split(" ", 3);
                    if (parts.length < 3) continue;
                    boolean bye = parts[0].equals("DECKMON1-BYE");
                    if (!bye && !parts[0].equals("DECKMON1")) continue;
                    final int port;
                    try { port = Integer.parseInt(parts[1]); } catch (NumberFormatException ex) { continue; }
                    final String ip = p.getAddress().getHostAddress(), name = parts[2];
                    main.post(() -> onBeacon(ip, port, name, bye));
                }
            } catch (IOException e) {
                if (running) SystemClock.sleep(3000);
            }
        }
    }

    private Bitmap decodeArt(byte[] raw) {
        BitmapFactory.Options opt = new BitmapFactory.Options();
        opt.inJustDecodeBounds = true;
        BitmapFactory.decodeByteArray(raw, 0, raw.length, opt);
        int side = Math.max(opt.outWidth, opt.outHeight), sample = 1;
        while (side / (sample * 2) >= 700) sample *= 2;
        opt = new BitmapFactory.Options();
        opt.inSampleSize = sample;
        return BitmapFactory.decodeByteArray(raw, 0, raw.length, opt);
    }

    @Override
    public boolean retryOften() {
        return online;
    }

    @Override
    public void onLine(Link l, String line) {
        try {
            JSONObject o = new JSONObject(line);
            long now = SystemClock.uptimeMillis();
            switch (o.optString("type")) {
                case "art": {
                    Bitmap b = decodeArt(Base64.decode(o.getString("data"), Base64.DEFAULT));
                    String id = o.getString("id");
                    if (b == null) return;
                    Cover cover = Cover.of(b);
                    main.post(() -> onArt(l, id, b, cover));
                    break;
                }
                case "media": {
                    Media m = media(o, now);
                    main.post(() -> onMedia(l, m));
                    break;
                }
                case "audio": {
                    boolean ready = o.optBoolean("ready"), stream = o.optBoolean("stream"), selected = o.optBoolean("selected");
                    main.post(() -> onAudio(l, ready, stream, selected));
                    break;
                }
                case "bye":
                    main.post(() -> {
                        Host h = hostOf(l);
                        if (h != null && h.online) hostDown(h);
                    });
                    break;
                case "": {
                    Snap s = Snap.parse(o);
                    Media m = media(o, now);
                    main.post(() -> onFrame(l, s, m));
                    break;
                }
            }
        } catch (JSONException | IllegalArgumentException ignored) {
        }
    }

    private static Media media(JSONObject o, long now) {
        JSONObject m = o.optJSONObject("media");
        return m == null ? null : new Media(m, now);
    }

    @Override
    public void onDown(Link l) {
        main.post(() -> {
            Host h = hostOf(l);
            if (h == null || !h.online) return;
            h.linked = false;
            h.droppedAt = SystemClock.uptimeMillis();
            Hub.changed();
            main.postDelayed(() -> {
                if (h.online && !h.linked && l.key.equals(h.endpoint)) hostDown(h);
            }, LINK_GRACE);
        });
    }
}
