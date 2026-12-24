package dev.deckmon;

import android.app.Activity;
import android.app.KeyguardManager;
import android.app.NotificationManager;
import android.app.admin.DevicePolicyManager;
import android.content.ComponentName;
import android.content.Intent;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.View;
import android.view.Window;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;

public class DashboardActivity extends Activity {
    static final long SLEEP_DELAY = 4000;
    static boolean visible;
    static DashboardActivity current;

    private DashboardView view;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final Runnable sleep = this::sleepNow;
    private final Runnable listener = this::onHubChanged;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        Window w = getWindow();
        if (Build.VERSION.SDK_INT >= 27) {
            setShowWhenLocked(true);
            setTurnScreenOn(true);
        } else {
            w.addFlags(WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED | WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON);
        }
        if (Build.VERSION.SDK_INT >= 28) {
            w.getAttributes().layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
        }
        w.setStatusBarColor(Theme.BG);
        w.setNavigationBarColor(Theme.BG);
        KeyguardManager km = getSystemService(KeyguardManager.class);
        if (km != null && !km.isKeyguardSecure()) km.requestDismissKeyguard(this, null);

        view = new DashboardView(this, () -> startActivity(new Intent(this, SetupActivity.class)));
        setContentView(view);
        DeckService.start(this);
    }

    @Override
    protected void onResume() {
        super.onResume();
        visible = true;
        current = this;
        getSystemService(NotificationManager.class).cancel(DeckService.NOTIF_WAKE);
        hideBars();
        Hub.listeners.add(listener);
        onHubChanged();
        view.start();
    }

    @Override
    protected void onPause() {
        super.onPause();
        visible = false;
        if (current == this) current = null;
        Hub.listeners.remove(listener);
        main.removeCallbacks(sleep);
        view.setLost(false);
        view.stop();
    }

    @Override
    public void onBackPressed() {
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) hideBars();
    }

    private void hideBars() {
        if (Build.VERSION.SDK_INT >= 30) {
            WindowInsetsController c = getWindow().getInsetsController();
            if (c != null) {
                c.hide(WindowInsets.Type.systemBars());
                c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
            }
        } else {
            getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                    | View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                    | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
                    | View.SYSTEM_UI_FLAG_LAYOUT_STABLE);
        }
    }

    private void keepOn(boolean on) {
        if (on) getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        else getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
    }

    private void onHubChanged() {
        Host h = Hub.primaryHost();
        keepOn(h != null && h.online || view.isLost());
        if (h != null && h.online) {
            main.removeCallbacks(sleep);
            view.setLost(false);
        }
        view.invalidate();
    }

    void primaryLost() {
        view.setLost(true);
        main.removeCallbacks(sleep);
        main.postDelayed(sleep, SLEEP_DELAY);
    }

    private void sleepNow() {
        Host h = Hub.primaryHost();
        if (h != null && h.online) return;
        view.setLost(false);
        keepOn(false);
        DevicePolicyManager dpm = getSystemService(DevicePolicyManager.class);
        ComponentName admin = new ComponentName(this, AdminReceiver.class);
        if (dpm != null && dpm.isAdminActive(admin)) dpm.lockNow();
    }
}
