package com.yago.mobile;

import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.Uri;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.Base64;
import org.json.JSONObject;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

public final class Bridge {
    private static final String ALIAS = "yago.credentials.v1";
    private static Context context;
    private static final Handler main = new Handler(Looper.getMainLooper());
    private static boolean serviceRequested;
    private static boolean closing;
    private static java.lang.ref.WeakReference<android.app.Activity> activity = new java.lang.ref.WeakReference<>(null);
    // Prevents queued playback publications from restarting the service during explicit shutdown.
    static boolean isClosing() { return closing; }
    // Requests native cleanup once after the notification close action.
    static void requestClose() {
        if (closing) return;
        closing = true;
        command("close-app");
    }
    // Removes YaGo's task and terminates its process after native playback and download cleanup.
    public static String closeApp(String ignored) {
        main.post(new Runnable() { @Override public void run() {
            closing = true;
            serviceRequested = false;
            try {
                context.stopService(new Intent(context, PlaybackService.class));
                android.app.ActivityManager manager = (android.app.ActivityManager) context.getSystemService(Context.ACTIVITY_SERVICE);
                for (android.app.ActivityManager.AppTask task : manager.getAppTasks()) task.finishAndRemoveTask();
            } finally {
                android.os.Process.killProcess(android.os.Process.myPid());
            }
        }});
        return "";
    }
    // Retains application context and only a weak reference to the current screen.
    public static void initialize(Context value) {
        context = value.getApplicationContext();
        if (value instanceof android.app.Activity) activity = new java.lang.ref.WeakReference<>((android.app.Activity) value);
    }
    // Routes Back through YaGo's navigation before allowing the task to move to the background.
    public static void navigateBack() { command("navigate-back"); }
    // Reads the opt-in compatibility setting for external media-session Pause commands.
    static boolean repeatPauseResumes() {
        return mediaControlPrefs().getBoolean("repeat-pause-resumes", false);
    }
    // Keeps media-control compatibility settings in the app's private preferences.
    private static SharedPreferences mediaControlPrefs() {
        return context.getSharedPreferences("media-controls", Context.MODE_PRIVATE);
    }
    // Lets the user choose and persist how the steering-wheel Play/Pause button behaves.
    public static String steeringWheelSettings(String ignored) {
        main.post(new Runnable() {
            // Opens the setting only on a live YaGo screen.
            @Override public void run() {
                android.app.Activity value = activity.get();
                if (value == null || value.isFinishing() || value.isDestroyed()) return;
                new android.app.AlertDialog.Builder(value)
                    .setTitle("Кнопки на руле")
                    .setSingleChoiceItems(new String[]{"Обычная пауза", "Повторная пауза возобновляет трек"},
                        repeatPauseResumes() ? 1 : 0, new android.content.DialogInterface.OnClickListener() {
                            // Saves the selection for the current media session and future launches.
                            @Override public void onClick(android.content.DialogInterface dialog, int which) {
                                mediaControlPrefs().edit().putBoolean("repeat-pause-resumes", which == 1).apply();
                            }
                        })
                    .setPositiveButton("Закрыть", null)
                    .show();
            }
        });
        return "";
    }
    // Opens the system folder picker in the current activity without retaining that activity.
    public static String localMusicChoose(String ignored) {
        main.post(new Runnable() { @Override public void run() {
            android.app.Activity value=activity.get(); if(value!=null) LocalMusic.choose(value);
        }});
        return "";
    }
    // Launches the installed recognition activity on the UI thread.
    public static String startVoiceSearch(String ignored) {
        main.post(new Runnable() { @Override public void run() {
            android.app.Activity owner = activity.get();
            if (owner == null || owner.isFinishing()) command("voice::unavailable");
            else VoiceSearch.start(owner);
        }});
        return "";
    }
    // Reports whether a folder has already been selected for the device source.
    public static String localMusicHasFolder(String ignored) { return Boolean.toString(LocalMusic.hasFolder(context)); }
    // Runs directory and metadata reads only on the calling Go worker thread.
    public static String localMusicScan(String id) throws Exception { return LocalMusic.scan(context,id); }
    // Releases providers blocked by a cancelled navigation or scan.
    public static String localMusicCancel(String id) { return LocalMusic.cancel(id); }
    // Transfers a document's read descriptor to the playback worker.
    public static String localMusicOpen(String uri) throws Exception { return LocalMusic.open(context,uri); }
    // Requires a validated connection and a live underlying network when a VPN remains connected offline.
    public static String networkOnline(String ignored) {
        android.net.ConnectivityManager manager=(android.net.ConnectivityManager)context.getSystemService(Context.CONNECTIVITY_SERVICE);
        android.net.NetworkCapabilities network=manager.getNetworkCapabilities(manager.getActiveNetwork());
        if (network==null || !network.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_INTERNET)
                || !network.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_VALIDATED)) return "false";
        if (!network.hasTransport(android.net.NetworkCapabilities.TRANSPORT_VPN)) return "true";
        for (android.net.Network candidate:manager.getAllNetworks()) {
            android.net.NetworkCapabilities underlying=manager.getNetworkCapabilities(candidate);
            if (underlying!=null && !underlying.hasTransport(android.net.NetworkCapabilities.TRANSPORT_VPN)
                    && underlying.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_INTERNET)
                    && underlying.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_VALIDATED)) return "true";
        }
        return "false";
    }
    // Minimizes only from the root screen; playback remains active.
    public static String minimize(String ignored) {
        main.post(new Runnable() { @Override public void run() {
            android.app.Activity value = activity.get(); if (value != null) value.moveTaskToBack(true);
        }});
        return "";
    }
    public static native void nativeCommand(String command);
    public static String autoResult(String json) { CarBrowser.deliver(json); return ""; }
    static void command(String command) {
        try { nativeCommand(command); } catch (UnsatisfiedLinkError ignored) { }
    }
    private static SharedPreferences prefs() {
        return context.getSharedPreferences("credentials", Context.MODE_PRIVATE);
    }
    private static synchronized SecretKey key() throws Exception {
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        if (store.containsAlias(ALIAS)) return (SecretKey) store.getKey(ALIAS, null);
        KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
        generator.init(new KeyGenParameterSpec.Builder(ALIAS,
                KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256).build());
        return generator.generateKey();
    }
    public static String credentialSave(String json) throws Exception { return saveCredential("token",json); }
    public static String mtsCredentialSave(String json) throws Exception { return saveCredential("mts-token", json); }
    public static String mtsCredentialRead(String ignored) throws Exception { return readCredential("mts-token"); }
    public static String mtsCredentialDelete(String ignored) {
        if (!prefs().edit().remove("mts-token").commit()) throw new IllegalStateException("Credential delete failed");
        return "";
    }
    public static String subsonicCredentialSave(String json) throws Exception { return saveCredential("subsonic-token",json); }
    public static String subsonicCredentialRead(String ignored) throws Exception { return readCredential("subsonic-token"); }
    public static String subsonicCredentialDelete(String ignored) {
        if (!prefs().edit().remove("subsonic-token").commit()) throw new IllegalStateException("Credential delete failed");
        return "";
    }
    public static String musifyCredentialSave(String json) throws Exception { return saveCredential("musify-token", json); }
    public static String musifyCredentialRead(String ignored) throws Exception { return readCredential("musify-token"); }
    public static String musifyCredentialDelete(String ignored) {
        if (!prefs().edit().remove("musify-token").commit()) throw new IllegalStateException("Credential delete failed");
        return "";
    }
    public static String zvukCredentialSave(String json) throws Exception { return saveCredential("zvuk-token",json); }
    public static String zvukCredentialRead(String ignored) throws Exception { return readCredential("zvuk-token"); }
    public static String zvukCredentialDelete(String ignored) { if(!prefs().edit().remove("zvuk-token").commit())throw new IllegalStateException("Credential delete failed");return ""; }
    public static String zvukAuthStart(String url) { return ZvukAuthBridge.start(context,url); }
    public static String zvukAuthPoll(String id) { return ZvukAuthBridge.poll(id); }
    public static String zvukAuthCancel(String id) { ZvukAuthBridge.cancel(context,id);return ""; }
    public static String mtsAuthStart(String url) { return MtsAuthBridge.start(context,url); }
    public static String mtsAuthPoll(String id) { return MtsAuthBridge.poll(id); }
    public static String mtsAuthCancel(String id) { MtsAuthBridge.cancel(context,id);return ""; }
public static String updateCredentialSave(String json) throws Exception { return saveCredential("update-token",json); }
private static String saveCredential(String name,String json) throws Exception {
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.ENCRYPT_MODE, key());
        byte[] ciphertext = cipher.doFinal(json.getBytes(StandardCharsets.UTF_8));
        String sealed = Base64.encodeToString(cipher.getIV(), Base64.NO_WRAP) + ":" +
                Base64.encodeToString(ciphertext, Base64.NO_WRAP);
        if (!prefs().edit().putString(name, sealed).commit()) throw new IllegalStateException("Credential write failed");
        return "";
    }
    public static String credentialRead(String ignored) throws Exception { return readCredential("token"); }
public static String updateCredentialRead(String ignored) throws Exception { return readCredential("update-token"); }
private static String readCredential(String name) throws Exception {
        String sealed = prefs().getString(name, null);
        if (sealed == null) return "";
        String[] fields = sealed.split(":", 2);
        if (fields.length != 2) throw new IllegalStateException("Invalid credential");
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.DECRYPT_MODE, key(), new GCMParameterSpec(128, Base64.decode(fields[0], Base64.NO_WRAP)));
        return new String(cipher.doFinal(Base64.decode(fields[1], Base64.NO_WRAP)), StandardCharsets.UTF_8);
    }
    public static String credentialDelete(String ignored) {
        if (!prefs().edit().remove("token").commit()) throw new IllegalStateException("Credential delete failed");
        return "";
    }
    public static String updateCredentialDelete(String ignored) { if (!prefs().edit().remove("update-token").commit()) throw new IllegalStateException("Credential delete failed"); return ""; }
public static String installUpdate(String json) throws Exception { return UpdateProvider.install(context,json); }
public static String updateUnmetered(String ignored) { android.net.ConnectivityManager c=(android.net.ConnectivityManager)context.getSystemService(Context.CONNECTIVITY_SERVICE); android.net.NetworkCapabilities n=c.getNetworkCapabilities(c.getActiveNetwork());return Boolean.toString(n!=null && n.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_NOT_METERED) && n.hasTransport(android.net.NetworkCapabilities.TRANSPORT_WIFI)); }
    static final class BrowserLinks {
        static boolean allowed(String raw) {
            return "https://ya.ru/device".equals(raw) || "https://github.com/login/device".equals(raw);
        }
    }
    public static String openURL(String raw) {
        if (!BrowserLinks.allowed(raw)) throw new IllegalArgumentException("Unsupported URL");
        Intent intent = new Intent(Intent.ACTION_VIEW, Uri.parse(raw)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        context.startActivity(intent);
        return "";
    }
    public static String publish(String json) throws Exception {
        JSONObject state = new JSONObject(json);
        final boolean active = state.optBoolean("active");
        final String value = json;
        main.post(new Runnable() { @Override public void run() {
            if (closing) return;
            if (!active) {
                if (!CarBrowser.inactive()) return;
                if (serviceRequested) context.stopService(new Intent(context, PlaybackService.class));
                serviceRequested = false;
                return;
            }
            Intent intent = PlaybackService.intent(context).setAction(PlaybackService.UPDATE).putExtra("state", value);
            try {
                if (!serviceRequested && Build.VERSION.SDK_INT >= 26) context.startForegroundService(intent);
                else context.startService(intent);
                serviceRequested = true;
            } catch (RuntimeException error) {
                serviceRequested = false;
                command("service-error");
            }
        }});
        return "";
    }
}
