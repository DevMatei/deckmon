package dev.deckmon;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

final class Hub {
    private Hub() {}

    static final Map<String, Host> hosts = new LinkedHashMap<>();
    static final List<Runnable> listeners = new ArrayList<>();
    static String primary = "";

    static void changed() {
        for (Runnable r : new ArrayList<>(listeners)) r.run();
    }

    static Host primaryHost() {
        Host h = hosts.get(primary);
        if (h != null) return h;
        for (Host x : hosts.values()) if (x.online) return x;
        return null;
    }
}
