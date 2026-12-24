package dev.deckmon;

import android.Manifest;
import android.app.Activity;
import android.app.NotificationManager;
import android.app.admin.DevicePolicyManager;
import android.content.ComponentName;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.content.res.ColorStateList;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.LayerDrawable;
import android.graphics.drawable.RippleDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.PowerManager;
import android.provider.Settings;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.util.HashSet;
import java.util.Set;

public class SetupActivity extends Activity {
    private static final int FILL = ViewGroup.LayoutParams.MATCH_PARENT, WRAP = ViewGroup.LayoutParams.WRAP_CONTENT;

    private static final String[] TABS = {"Computers", "Look", "Pages", "Phone"};

    private interface Pick {
        void on(int i);
    }

    private final Runnable listener = this::refresh, recolour = this::recolour;
    private Cover cover;
    private SharedPreferences prefs;
    private int accent;
    private TextView title, done;
    private LinearLayout page, tabs, pane, computers, permissions;
    private ScrollView scroll;
    private int tab;
    private String open = "", lastComputers = "", lastPermissions = "";

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        prefs = getSharedPreferences("deckmon", MODE_PRIVATE);
        if (Build.VERSION.SDK_INT >= 28) {
            getWindow().getAttributes().layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
        }
        DeckService.start(this);

        page = new LinearLayout(this);
        LinearLayout side = column();
        title = text("Settings", 28, 500, Theme.ON_SURFACE);
        title.setLetterSpacing(-0.02f);
        title.setPadding(0, 0, 0, dp(12));
        side.addView(title);
        tabs = column();
        side.addView(tabs, new LinearLayout.LayoutParams(FILL, 0, 1));
        done = text("Done", 17, 500, Theme.ON_SURFACE);
        done.setGravity(Gravity.CENTER_VERTICAL);
        done.setOnClickListener(v -> startActivity(new Intent(this, DashboardActivity.class)));
        side.addView(done, new LinearLayout.LayoutParams(FILL, dp(56)));
        page.addView(side, new LinearLayout.LayoutParams(dp(190), FILL));

        pane = column();
        scroll = new ScrollView(this);
        scroll.setVerticalScrollBarEnabled(false);
        scroll.addView(pane);
        LinearLayout.LayoutParams rest = new LinearLayout.LayoutParams(0, FILL, 1);
        rest.leftMargin = dp(40);
        page.addView(scroll, rest);

        computers = column();
        permissions = column();
        page.setOnApplyWindowInsetsListener((v, in) -> {
            int l = 0, r = 0, keyboard = 0;
            if (Build.VERSION.SDK_INT >= 28 && in.getDisplayCutout() != null) {
                l = in.getDisplayCutout().getSafeInsetLeft();
                r = in.getDisplayCutout().getSafeInsetRight();
            }
            if (Build.VERSION.SDK_INT >= 30) keyboard = in.getInsets(WindowInsets.Type.ime()).bottom;
            page.setPadding(Math.max(dp(28), l + dp(15)), dp(20), Math.max(dp(28), r + dp(15)), Math.max(dp(12), keyboard));
            return in;
        });
        setContentView(page);
        if (b != null) tab = b.getInt("tab");
        cover = current();
        build();
    }

    @Override
    protected void onSaveInstanceState(Bundle b) {
        super.onSaveInstanceState(b);
        b.putInt("tab", tab);
    }

    @Override
    protected void onResume() {
        super.onResume();
        Hub.listeners.add(listener);
        refresh();
    }

    @Override
    protected void onPause() {
        super.onPause();
        Hub.listeners.remove(listener);
        page.removeCallbacks(recolour);
    }

    @Override
    public void onWindowFocusChanged(boolean focus) {
        super.onWindowFocusChanged(focus);
        if (!focus || Build.VERSION.SDK_INT < 30) return;
        WindowInsetsController c = getWindow().getInsetsController();
        if (c == null) return;
        c.hide(WindowInsets.Type.systemBars());
        c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
    }

    private Cover current() {
        Host h = Hub.primaryHost();
        return prefs.getBoolean("artTheme", true) && h != null && h.online && h.hasArt() ? h.cover : null;
    }

    private void recolour() {
        boolean typing = Build.VERSION.SDK_INT >= 30 && page.getRootWindowInsets() != null
                && page.getRootWindowInsets().isVisible(WindowInsets.Type.ime());
        if (typing || cover == current()) return;
        cover = current();
        build();
    }

    private void tint() {
        Theme.tint(cover == null ? Theme.SEEDS[0] : cover.base, cover == null ? 0 : 1);
    }

    private void build() {
        tint();
        accent = cover == null ? Theme.SEEDS[prefs.getInt("seed", 0) % Theme.SEEDS.length] : cover.accent;
        page.setBackgroundColor(Theme.BG);
        title.setTextColor(Theme.ON_SURFACE);
        done.setTextColor(Theme.ON_SURFACE);
        tabs.removeAllViews();
        for (int i = 0; i < TABS.length; i++) {
            int index = i;
            LinearLayout row = row(TABS[i], i == tab ? accent : Theme.ON_VARIANT, 56);
            ((TextView) row.getChildAt(0)).setTextSize(17);
            row.setOnClickListener(v -> {
                if (tab == index) return;
                tab = index;
                open = "";
                scroll.scrollTo(0, 0);
                build();
            });
            tabs.addView(row);
        }
        pane.removeAllViews();
        lastComputers = lastPermissions = "";
        if (tab == 0) {
            pane.addView(computers);
            pane.addView(address());
            pane.addView(permissions);
            refresh();
        } else if (tab == 1) {
            look();
        } else if (tab == 2) {
            pages();
        } else {
            phone();
        }
    }

    private void refresh() {
        tint();
        page.removeCallbacks(recolour);
        if (cover != current()) page.postDelayed(recolour, 500);
        StringBuilder key = new StringBuilder(Hub.primary).append('|').append(open);
        for (Host h : Hub.hosts.values()) key.append('|').append(h.name).append(h.online);
        if (DeckService.instance != null) key.append(DeckService.instance.links.keySet());
        if (!key.toString().equals(lastComputers)) {
            lastComputers = key.toString();
            computers();
        }
        permissions();
    }

    private void computers() {
        computers.removeAllViews();
        Set<String> named = new HashSet<>();
        for (Host h : Hub.hosts.values()) {
            named.add(h.name);
            boolean main = h.name.equals(Hub.primary);
            computer(h.name, !h.online ? "Offline" : main ? "Main" : "Online", h.online, main);
        }
        if (DeckService.instance != null) {
            for (Link e : DeckService.instance.links.values()) {
                String name = e.name == null || e.name.isEmpty() ? e.key : e.name;
                if (named.add(name)) computer(name, "Connecting", false, false);
            }
        }
        if (named.isEmpty()) computers.addView(row("None found yet", Theme.ON_VARIANT, 56));
    }

    private void computer(String name, String state, boolean online, boolean main) {
        LinearLayout row = row(name, online ? Theme.ON_SURFACE : Theme.ON_VARIANT, 56);
        if (name.equals(open)) {
            if (!main) action(row, "Make main", accent, () -> DeckService.instance.setPrimary(name));
            action(row, "Forget", Theme.ON_SURFACE, () -> DeckService.instance.forget(name));
        } else {
            row.addView(text(state, 16, 500, main && online ? accent : Theme.ON_VARIANT));
        }
        row.setOnClickListener(v -> {
            open = name.equals(open) ? "" : name;
            refresh();
        });
        computers.addView(row);
    }

    private void action(LinearLayout row, String name, int color, Runnable act) {
        TextView t = text(name, 16, 500, color);
        t.setGravity(Gravity.CENTER_VERTICAL);
        t.setPadding(dp(32), 0, 0, 0);
        t.setOnClickListener(v -> {
            open = "";
            if (DeckService.instance != null) act.run();
            refresh();
        });
        row.addView(t, new LinearLayout.LayoutParams(WRAP, FILL));
    }

    private View address() {
        LinearLayout row = row(null, 0, 56);
        EditText ip = new EditText(this);
        ip.setHint("Add by IP address");
        ip.setHintTextColor(Theme.ON_VARIANT);
        ip.setTextColor(Theme.ON_SURFACE);
        ip.setTextSize(16);
        ip.setTypeface(Theme.weight(500));
        ip.setSingleLine(true);
        ip.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        ip.setImeOptions(EditorInfo.IME_ACTION_DONE | EditorInfo.IME_FLAG_NO_EXTRACT_UI | EditorInfo.IME_FLAG_NO_FULLSCREEN);
        ip.setBackground(null);
        ip.setPadding(0, 0, 0, 0);
        ip.setOnEditorActionListener((v, action, event) -> {
            add(ip);
            return false;
        });
        row.addView(ip, new LinearLayout.LayoutParams(0, FILL, 1));
        TextView add = text("Add", 16, 500, Theme.ON_VARIANT);
        add.setGravity(Gravity.CENTER_VERTICAL);
        add.setPadding(dp(24), 0, 0, 0);
        add.setOnClickListener(v -> add(ip));
        row.addView(add, new LinearLayout.LayoutParams(WRAP, FILL));
        return row;
    }

    private void add(EditText ip) {
        String host = ip.getText().toString().trim();
        if (host.isEmpty() || DeckService.instance == null) return;
        int port = DeckService.AGENT_PORT, colon = host.lastIndexOf(':');
        if (colon > 0) {
            try {
                port = Integer.parseInt(host.substring(colon + 1));
            } catch (NumberFormatException ignored) {}
            host = host.substring(0, colon);
        }
        DeckService.instance.addLink(host, port, "", true);
        ip.setText("");
    }

    private void permissions() {
        String app = getPackageName();
        ComponentName admin = new ComponentName(this, AdminReceiver.class);
        Uri self = Uri.parse("package:" + app);
        boolean notify = Build.VERSION.SDK_INT < 33 || checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED;
        boolean overlay = Settings.canDrawOverlays(this);
        boolean wake = Build.VERSION.SDK_INT < 34 || getSystemService(NotificationManager.class).canUseFullScreenIntent();
        boolean battery = getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(app);
        boolean lock = getSystemService(DevicePolicyManager.class).isAdminActive(admin);
        String key = "" + notify + overlay + wake + battery + lock;
        if (key.equals(lastPermissions)) return;
        lastPermissions = key;
        permissions.removeAllViews();
        if (notify && overlay && wake && battery && lock) return;
        permissions.addView(header("Needs permission"));
        if (!notify) allow("Stay connected", () -> requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1));
        if (!overlay) allow("Open by itself", () -> startActivity(new Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION, self)));
        if (!wake) allow("Turn the screen on", () -> startActivity(new Intent(Settings.ACTION_MANAGE_APP_USE_FULL_SCREEN_INTENT, self)));
        if (!battery) allow("Run with the screen off", () -> startActivity(new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, self)));
        if (!lock) allow("Turn the screen off", () -> startActivity(new Intent(DevicePolicyManager.ACTION_ADD_DEVICE_ADMIN)
                .putExtra(DevicePolicyManager.EXTRA_DEVICE_ADMIN, admin)
                .putExtra(DevicePolicyManager.EXTRA_ADD_EXPLANATION, "Used to turn the screen off when your computer shuts down.")));
    }

    private void allow(String name, Runnable open) {
        LinearLayout row = row(name, Theme.ON_SURFACE, 56);
        row.addView(text("Allow", 16, 500, accent));
        row.setOnClickListener(v -> attempt(open));
        permissions.addView(row);
    }

    private void phone() {
        link("Phone settings", () -> startActivity(new Intent(Settings.ACTION_SETTINGS)));
        link("Other apps", this::otherLauncher);
        link("Change home screen", () -> startActivity(new Intent(Settings.ACTION_HOME_SETTINGS)));
    }

    private void link(String name, Runnable open) {
        LinearLayout row = row(name, Theme.ON_SURFACE, 56);
        row.setOnClickListener(v -> attempt(open));
        pane.addView(row);
    }

    private static void attempt(Runnable open) {
        try {
            open.run();
        } catch (RuntimeException ignored) {}
    }

    private void otherLauncher() {
        Intent home = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME);
        for (ResolveInfo found : getPackageManager().queryIntentActivities(home, 0)) {
            String app = found.activityInfo.packageName;
            if (app.equals(getPackageName()) || app.equals("com.android.settings")) continue;
            startActivity(new Intent(home).setClassName(app, found.activityInfo.name).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
            return;
        }
        startActivity(new Intent(Settings.ACTION_SETTINGS));
    }

    private void look() {
        colours();
        toggle("Use album colours", "artTheme");
        toggle("Open music when a song starts", "autoMusic");
    }

    private void pages() {
        Layout layout = Layout.load(prefs);
        for (String id : layout.order) {
            int at = layout.page.get(id);
            LinearLayout row = row(Layout.NAMES[Layout.index(id)], at == 0 ? Theme.ON_VARIANT : Theme.ON_SURFACE, 52);
            choices(row, new String[]{"Page 1", "Page 2", "Off"}, at == 0 ? 2 : at - 1, i -> {
                layout.page.put(id, i == 2 ? 0 : i + 1);
                layout.save(prefs);
                build();
            });
            move(row, layout, id, "↑", -1);
            move(row, layout, id, "↓", 1);
            pane.addView(row);
        }
    }

    private void colours() {
        LinearLayout row = row("Colour", Theme.ON_SURFACE, 56);
        for (int i = 0; i < Theme.SEEDS.length; i++) {
            int index = i;
            boolean on = i == prefs.getInt("seed", 0) % Theme.SEEDS.length;
            LayerDrawable swatch = new LayerDrawable(new Drawable[]{
                    new ColorDrawable(Theme.SEEDS[i]), new ColorDrawable(on ? Theme.ON_SURFACE : Theme.BG)});
            swatch.setLayerInset(0, dp(10), dp(15), dp(10), dp(15));
            swatch.setLayerInset(1, dp(10), dp(45), dp(10), dp(9));
            View v = new View(this);
            v.setBackground(swatch);
            v.setContentDescription("Colour " + (i + 1));
            v.setOnClickListener(x -> {
                prefs.edit().putInt("seed", index).apply();
                build();
            });
            LinearLayout.LayoutParams at = new LinearLayout.LayoutParams(dp(58), dp(56));
            if (i == Theme.SEEDS.length - 1) at.rightMargin = dp(-10);
            row.addView(v, at);
        }
        pane.addView(row);
    }

    private void toggle(String name, String key) {
        boolean on = prefs.getBoolean(key, true);
        LinearLayout row = row(name, Theme.ON_SURFACE, 56);
        row.addView(text(on ? "On" : "Off", 16, 500, on ? accent : Theme.ON_VARIANT));
        row.setOnClickListener(v -> {
            prefs.edit().putBoolean(key, !on).apply();
            cover = current();
            build();
        });
        pane.addView(row);
    }

    private void choices(LinearLayout row, String[] names, int chosen, Pick pick) {
        for (int i = 0; i < names.length; i++) {
            int index = i;
            TextView t = text(names[i], 16, 500, i == chosen ? accent : Theme.OUTLINE);
            t.setGravity(Gravity.CENTER);
            t.setOnClickListener(v -> pick.on(index));
            row.addView(t, new LinearLayout.LayoutParams(dp(i == 2 ? 56 : 76), FILL));
        }
    }

    private void move(LinearLayout row, Layout layout, String id, String arrow, int by) {
        int to = layout.order.indexOf(id) + by;
        boolean can = to >= 0 && to < layout.order.size();
        TextView t = text(arrow, 20, 400, can ? Theme.ON_VARIANT : Theme.BG);
        t.setGravity(Gravity.CENTER);
        if (can) {
            t.setContentDescription(by < 0 ? "Move up" : "Move down");
            t.setOnClickListener(v -> {
                layout.move(id, by);
                layout.save(prefs);
                build();
            });
        }
        LinearLayout.LayoutParams at = new LinearLayout.LayoutParams(dp(56), FILL);
        if (by < 0) at.leftMargin = dp(12);
        else at.rightMargin = dp(-20);
        row.addView(t, at);
    }

    private int dp(float v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }

    private LinearLayout column() {
        LinearLayout l = new LinearLayout(this);
        l.setOrientation(LinearLayout.VERTICAL);
        return l;
    }

    private TextView text(String s, float size, int weight, int color) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(size);
        t.setTextColor(color);
        t.setTypeface(Theme.weight(weight));
        return t;
    }

    private TextView header(String s) {
        TextView t = text(s, 13, 500, Theme.ON_VARIANT);
        t.setPadding(0, dp(20), 0, dp(8));
        return t;
    }

    private LinearLayout row(String name, int color, int height) {
        LinearLayout row = new LinearLayout(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        LayerDrawable lined = new LayerDrawable(new Drawable[]{new ColorDrawable(Theme.OUTLINE_VAR), new ColorDrawable(Theme.BG)});
        lined.setLayerInset(1, 0, dp(0.75f), 0, 0);
        row.setBackground(new RippleDrawable(ColorStateList.valueOf(Theme.CONT_HIGHEST), lined, new ColorDrawable(0xFFFFFFFF)));
        row.setLayoutParams(new LinearLayout.LayoutParams(FILL, dp(height)));
        if (name != null) {
            TextView t = text(name, 16, 500, color);
            t.setSingleLine(true);
            row.addView(t, new LinearLayout.LayoutParams(0, WRAP, 1));
        }
        return row;
    }
}
