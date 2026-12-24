package dev.deckmon;

import android.content.SharedPreferences;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

final class Layout {
    static final String[] IDS = {"cpu", "memory", "gpu", "network", "storage", "apps", "media"};
    static final String[] NAMES = {"Processor", "Memory", "Graphics", "Network", "Storage", "Apps", "Music"};
    static final int[] DEFAULT_PAGE = {1, 1, 1, 1, 1, 1, 2};
    private static final String KEY = "layout4", OLD_KEY = "layout3";

    final List<String> order = new ArrayList<>();
    final Map<String, Integer> page = new HashMap<>();

    static int index(String id) { return Arrays.asList(IDS).indexOf(id); }

    static Layout load(SharedPreferences p) {
        Layout l = new Layout();
        try {
            JSONObject o = new JSONObject(p.getString(KEY, p.getString(OLD_KEY, "{}")));
            JSONArray a = o.optJSONArray("order");
            JSONObject pg = o.optJSONObject("page");
            if (a != null) for (int i = 0; i < a.length(); i++) {
                String id = a.getString(i);
                if (index(id) >= 0 && !l.order.contains(id)) l.order.add(id);
            }
            if (pg != null) for (String id : IDS) if (pg.has(id)) l.page.put(id, pg.getInt(id));
        } catch (Exception ignored) {}
        for (int i = 0; i < IDS.length; i++) {
            if (!l.page.containsKey(IDS[i])) {
                l.page.put(IDS[i], IDS[i].equals("gpu") ? l.page.get("memory") : DEFAULT_PAGE[i]);
            }
            if (!l.order.contains(IDS[i])) {
                if (IDS[i].equals("gpu")) l.order.add(l.order.indexOf("memory") + 1, "gpu");
                else l.order.add(IDS[i]);
            }
        }
        return l;
    }

    void save(SharedPreferences p) {
        try {
            JSONObject o = new JSONObject();
            o.put("order", new JSONArray(order));
            JSONObject pg = new JSONObject();
            for (Map.Entry<String, Integer> e : page.entrySet()) pg.put(e.getKey(), e.getValue());
            o.put("page", pg);
            p.edit().putString(KEY, o.toString()).apply();
        } catch (Exception ignored) {}
    }

    List<String> tiles(int pg) {
        List<String> out = new ArrayList<>();
        for (String id : order) if (page.get(id) == pg) out.add(id);
        return out;
    }

    void move(String id, int delta) {
        int i = order.indexOf(id), j = i + delta;
        if (i < 0 || j < 0 || j >= order.size()) return;
        order.remove(i);
        order.add(j, id);
    }
}
