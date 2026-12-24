package dev.deckmon;

import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.BatteryManager;
import android.os.SystemClock;

final class Battery {
    private Battery() {}

    static final int LOW = 20, CRITICAL = 10;
    private static final String KEY = "batteryPace";

    static int level = -1;
    static boolean plugged, full;
    private static final BatteryModel model = new BatteryModel();

    static void load(SharedPreferences p) {
        model.load(p.getString(KEY, ""));
        p.edit().remove("drainRate").remove("chargeRate").remove("batteryModel").apply();
    }

    static boolean update(Context c, Intent i, SharedPreferences p) {
        int raw = i.getIntExtra(BatteryManager.EXTRA_LEVEL, -1);
        if (raw < 0) return false;
        int now = Math.round(100f * raw / Math.max(1, i.getIntExtra(BatteryManager.EXTRA_SCALE, 100)));
        boolean plug = i.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) != 0;
        boolean changed = now != level || plug != plugged;
        level = now;
        plugged = plug;
        full = now >= 100 || i.getIntExtra(BatteryManager.EXTRA_STATUS, 0) == BatteryManager.BATTERY_STATUS_FULL;
        sample(c, p);
        return changed;
    }

    static void sample(Context c, SharedPreferences p) {
        if (level < 0) return;
        BatteryManager bm = c.getSystemService(BatteryManager.class);
        long charge = bm.getLongProperty(BatteryManager.BATTERY_PROPERTY_CHARGE_COUNTER);
        if (model.update(level, plugged, Math.max(0, charge), SystemClock.elapsedRealtime())) {
            p.edit().putString(KEY, model.save()).apply();
        }
    }

    static void setActive(boolean on) {
        model.setActive(on);
    }

    static boolean low() {
        return !plugged && level >= 0 && level <= LOW;
    }

    static String estimate() {
        if (level < 0) return "";
        if (plugged && full) return "charged";
        if (!plugged && level <= BatteryModel.CHARGE_AT) return "charge now";
        long left = model.millisLeft(SystemClock.elapsedRealtime());
        if (left < 0) return plugged ? "charging" : "";
        return (plugged ? "full in " : "charge in ") + BatteryModel.span(left);
    }
}
