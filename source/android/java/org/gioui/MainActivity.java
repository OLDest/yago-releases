// GioView lifecycle integration follows GioActivity (Gio authors, MIT).
package org.gioui;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.Configuration;
import android.os.Build;
import android.os.Bundle;
import android.widget.FrameLayout;
import org.gioui.GioView;
import com.yago.mobile.Bridge;
import com.yago.mobile.LocalMusic;
import com.yago.mobile.VoiceSearch;

public final class MainActivity extends Activity {
    private GioView view;
    private Object backCallback;
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        Bridge.initialize(this);
        setVolumeControlStream(android.media.AudioManager.STREAM_MUSIC);
        FrameLayout layer = new FrameLayout(this);
        view = new GioView(this);
        view.setLayoutParams(new FrameLayout.LayoutParams(-1, -1));
        view.setFocusable(true);
        view.setFocusableInTouchMode(true);
        layer.addView(view);
        setContentView(layer);
        view.onIntentEvent(getIntent());
        if (Build.VERSION.SDK_INT >= 33) backCallback = BackApi33.register(this);
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
    }
    @Override public void onStart() { super.onStart(); view.start(); }
    @Override public void onStop() { view.stop(); super.onStop(); }
    @Override public void onPause() { super.onPause(); view.pause(); }
    @Override public void onResume() { super.onResume(); view.resume(); }
    // Unregisters the modern Back handler before disposing the Gio view.
    @Override public void onDestroy() {
        if (Build.VERSION.SDK_INT >= 33 && backCallback != null) BackApi33.unregister(this,backCallback);
        view.destroy(); super.onDestroy();
    }
    @Override public void onConfigurationChanged(Configuration c) { super.onConfigurationChanged(c); view.configurationChanged(); }
    @Override public void onLowMemory() { super.onLowMemory(); GioView.onLowMemory(); }
    // Lets YaGo dismiss transient UI and return through screens before minimizing the task.
    @Override public void onBackPressed() { Bridge.navigateBack(); }
    @Override protected void onNewIntent(Intent intent) { super.onNewIntent(intent); setIntent(intent); view.onIntentEvent(intent); }
    // Routes the folder picker and speech recognition results to their respective controllers.
    @Override protected void onActivityResult(int request, int result, Intent data) {
        if (!VoiceSearch.result(request,result,data) && !LocalMusic.result(this,request,result,data))
            super.onActivityResult(request,result,data);
    }
    private static final class BackApi33 {
        // Keeps new Back API classes out of older Android class-loading paths.
        static Object register(Activity activity) {
            android.window.OnBackInvokedCallback callback = new android.window.OnBackInvokedCallback() {
                @Override public void onBackInvoked() { Bridge.navigateBack(); }
            };
            activity.getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT,callback);
            return callback;
        }
        // Releases the dispatcher callback when the owning activity is destroyed.
        static void unregister(Activity activity,Object callback) {
            activity.getOnBackInvokedDispatcher().unregisterOnBackInvokedCallback((android.window.OnBackInvokedCallback) callback);
        }
    }
}
