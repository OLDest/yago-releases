package com.yago.mobile;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.media.MediaDescription;
import android.media.browse.MediaBrowser.MediaItem;
import android.os.Handler;
import android.os.Looper;
import android.service.media.MediaBrowserService;
import org.json.JSONArray;
import org.json.JSONObject;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicLong;

// Shares the phone's media session and controller; no second player or credentials.
final class CarBrowser {
    private static final Handler MAIN = new Handler(Looper.getMainLooper());
    private static final AtomicLong SERIAL = new AtomicLong();
    private static CarBrowser current;
    private final Map<String, MediaBrowserService.Result<List<MediaItem>>> pending = new HashMap<>();
    private final Map<String, Runnable> deadlines = new HashMap<>();
    private String playRequest;
    private Runnable playTimeout;
    private final PlaybackService service;
    CarBrowser(PlaybackService service) { this.service = service; current = this; }

    // Verify UID ownership before trusting system hosts or Google's signed host.
    static boolean trusted(Context c, String pkg, int uid) {
        PackageManager pm = c.getPackageManager();
        String[] packages = pm.getPackagesForUid(uid);
        boolean owns = false;
        if (packages != null) for (String p : packages) if (p.equals(pkg)) owns = true;
        if (!owns) return false;
        if (uid == android.os.Process.myUid() || uid == android.os.Process.SYSTEM_UID) return true;
        try {
            ApplicationInfo info = pm.getApplicationInfo(pkg, 0);
            if ((info.flags & (ApplicationInfo.FLAG_SYSTEM | ApplicationInfo.FLAG_UPDATED_SYSTEM_APP)) != 0) return true;
            return "com.google.android.projection.gearhead".equals(pkg)
                && pm.checkSignatures(pkg, "com.google.android.gms") == PackageManager.SIGNATURE_MATCH;
        } catch (PackageManager.NameNotFoundException e) { return false; }
    }
    private static MediaItem item(String id, String title, String subtitle, boolean play) {
        return new MediaItem(new MediaDescription.Builder().setMediaId(id).setTitle(title).setSubtitle(subtitle).build(),
            play ? MediaItem.FLAG_PLAYABLE : MediaItem.FLAG_BROWSABLE);
    }
    void load(String parent, MediaBrowserService.Result<List<MediaItem>> result) {
        if (parent == null || parent.length() > 3000 || pending.size() >= 16) { result.sendResult(null); return; }
        result.detach();
        String request = Long.toString(SERIAL.incrementAndGet());
        pending.put(request, result);
        Runnable timeout = new Runnable() { @Override public void run() { finish(request, null); } };
        deadlines.put(request, timeout);
        MAIN.postDelayed(timeout, 25000);
        command(request, parent, false);
    }
    void play(String id) {
        if (id == null || id.length() > 3000) return;
        // A user play action permits media foreground startup. Post notification immediately.
        service.startForCar();
        if (playTimeout != null) MAIN.removeCallbacks(playTimeout);
        playRequest = "play:" + SERIAL.incrementAndGet();
        playTimeout = new Runnable() { @Override public void run() {
            Bridge.command("stop");
            service.carError("Музыка не загрузилась. Проверьте подключение и вход на телефоне.");
            playRequest = null;
        }};
        MAIN.postDelayed(playTimeout, 25000);
        command(playRequest, id, true);
    }
    void cancelPlay() {
        if (playRequest == null) return;
        if (playTimeout != null) MAIN.removeCallbacks(playTimeout);
        playRequest = null;
        service.carCancelled();
    }
    private void command(String request, String id, boolean play) {
        try {
            JSONObject v = new JSONObject(); v.put("request", request); v.put("id", id); v.put("play", play);
            Bridge.command("auto:" + v.toString());
        } catch (org.json.JSONException e) { finish(request, null); }
    }
    static void deliver(String json) {
        MAIN.post(new Runnable() { @Override public void run() {
            CarBrowser c = current;
            if (c == null) return;
            try {
                JSONObject v = new JSONObject(json);
                String request = v.getString("request");
                if ("refresh".equals(request)) {
                    c.service.notifyChildrenChanged("root");
                    return;
                }
                if (request.startsWith("play:")) {
                    if (!request.equals(c.playRequest)) return;
                    MAIN.removeCallbacks(c.playTimeout);
                    c.playRequest = null;
                    if (v.has("error")) c.service.carError(v.getString("error"));
                    return;
                }
                if (!c.pending.containsKey(request)) return;
                if (v.has("error")) { c.finish(request, null); return; }
                JSONArray values = v.optJSONArray("items");
                List<MediaItem> items = new ArrayList<>();
                // Go sends one bounded page, including play and continuation items.
                if (values != null) for (int i = 0; i < values.length(); i++) {
                    JSONObject row = values.getJSONObject(i);
                    items.add(item(row.getString("id"), row.getString("title"), row.optString("artist"), row.optBoolean("playable")));
                }
                c.finish(request, items);
            } catch (org.json.JSONException ignored) { }
        }});
    }
    static boolean inactive() {
        if (current != null) {
            if (current.playRequest != null) return false;
            current.service.inactive();
        }
        return true;
    }
    private void finish(String request, List<MediaItem> items) {
        Runnable deadline = deadlines.remove(request);
        if (deadline != null) MAIN.removeCallbacks(deadline);
        MediaBrowserService.Result<List<MediaItem>> result = pending.remove(request);
        if (result != null) result.sendResult(items);
    }
    void close() {
        if (playTimeout != null) MAIN.removeCallbacks(playTimeout);
        for (String request : new ArrayList<>(pending.keySet())) finish(request, null);
        if (current == this) current = null;
    }
}
