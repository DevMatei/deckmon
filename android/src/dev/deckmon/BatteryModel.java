package dev.deckmon;

import java.util.Arrays;

final class BatteryModel {
    static final int CHARGE_AT = 15;
    static final int ACTIVE = 0, STANDBY = 1, CHARGE_LOW = 2, CHARGE_HIGH = 3, CHARGE_TOP = 4;
    private static final int MODES = 5, WINDOW = 8;
    private static final long FASTEST = 20_000, SLOWEST = 12 * 3_600_000L;
    private static final long HIGH_LIMIT = 3 * 60_000, TOP_LIMIT = 6 * 60_000;
    private static final double ENOUGH = 0.25;

    private final double[] learned = new double[MODES];
    private final int[] samples = new int[MODES];

    private int level = -1, runMode;
    private boolean plugged, active = true;
    private double capacity, position;
    private double runFrom, learnFrom, lastStep;
    private long runStart, learnStart, lastEdge;

    private int mode() {
        if (!plugged) return active ? ACTIVE : STANDBY;
        return position < 80 ? CHARGE_LOW : position < 90 ? CHARGE_HIGH : CHARGE_TOP;
    }

    void setActive(boolean on) {
        if (on == active) return;
        active = on;
        if (!plugged) restart();
    }

    private void restart() {
        runStart = lastEdge = 0;
        runMode = mode();
    }

    boolean update(int newLevel, boolean nowPlugged, double charge, long now) {
        if (level < 0 || nowPlugged != plugged) {
            plugged = nowPlugged;
            level = newLevel;
            capacity = charge * 100 / (newLevel + 0.5);
            if (capacity < 500_000 || capacity > 20_000_000) capacity = 0;
            position = place(charge);
            restart();
            return false;
        }
        level = newLevel;
        double at = place(charge), moved = plugged ? at - position : position - at;
        if (moved <= 0.001) return false;
        position = at;
        lastStep = moved;
        lastEdge = now;
        if (runStart == 0 || mode() != runMode) {
            runMode = mode();
            runStart = learnStart = now;
            runFrom = learnFrom = at;
            return false;
        }
        double since = Math.abs(at - learnFrom);
        if (since < 0.99) return false;
        learn(runMode, (now - learnStart) / since);
        learnFrom = at;
        learnStart = now;
        return true;
    }

    private double place(double charge) {
        return capacity > 0 && charge > 0 ? Math.min(100, charge * 100 / capacity) : level;
    }

    private void learn(int m, double each) {
        if (each < FASTEST || each > SLOWEST) return;
        samples[m] = Math.min(WINDOW, samples[m] + 1);
        learned[m] += (each - learned[m]) / samples[m];
    }

    private double pace() {
        int m = mode();
        double usual = learned[m];
        double seen = runStart == 0 || m != runMode ? 0 : Math.abs(position - runFrom);
        if (seen >= ENOUGH) {
            double now = (lastEdge - runStart) / seen;
            double trust = usual == 0 ? 1 : seen / (seen + (plugged ? 0.3 : 1.5));
            return now * trust + usual * (1 - trust);
        }
        return plugged ? 0 : usual;
    }

    long millisLeft(long now) {
        if (level < 0) return -1;
        if (!plugged && level <= CHARGE_AT || plugged && level >= 100) return 0;
        double pace = pace();
        if (pace <= 0) return -1;
        double total;
        if (plugged) {
            double high = Math.max(pace, HIGH_LIMIT), top = Math.max(pace, TOP_LIMIT);
            if (position >= 80) high = pace;
            if (position >= 90) top = pace;
            total = span(position, 0, 80) * pace + span(position, 80, 90) * high + span(position, 90, 100) * top;
        } else {
            total = Math.max(0.1, position - CHARGE_AT) * pace;
        }
        if (lastEdge > 0) total -= Math.min(now - lastEdge, 0.9 * lastStep * pace);
        return Math.max(60_000, Math.round(total));
    }

    private static double span(double at, double from, double to) {
        return Math.max(0, to - Math.max(at, from));
    }

    String save() {
        StringBuilder b = new StringBuilder();
        for (int i = 0; i < MODES; i++) b.append(Math.round(learned[i])).append(':').append(samples[i]).append(' ');
        return b.toString().trim();
    }

    void load(String s) {
        String[] parts = s.trim().split(" ");
        if (parts.length != MODES) return;
        try {
            for (int i = 0; i < MODES; i++) {
                String[] p = parts[i].split(":");
                learned[i] = Long.parseLong(p[0]);
                samples[i] = Math.min(WINDOW, Integer.parseInt(p[1]));
            }
        } catch (RuntimeException e) {
            Arrays.fill(learned, 0);
            Arrays.fill(samples, 0);
        }
    }

    static String span(long millis) {
        long min = Math.round(millis / 60_000.0);
        long step = min >= 60 ? 10 : 5;
        min = Math.max(step, Math.round(min / (double) step) * step);
        if (min < 60) return min + " min";
        long h = min / 60, m = min % 60;
        if (h >= 48) return h / 24 + " days";
        return h >= 10 || m == 0 ? h + " h" : h + " h " + m + " min";
    }
}
