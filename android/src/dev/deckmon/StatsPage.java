package dev.deckmon;

import android.graphics.RectF;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

final class StatsPage {
    private static final float GAP = 30, SECTION_GAP = 14;

    private final Ui ui;
    private final Spring cpu = new Spring(260, 1), mem = new Spring(260, 1), gpu = new Spring(260, 1);
    private Spring[] cores = new Spring[0];

    StatsPage(Ui ui) {
        this.ui = ui;
    }

    boolean moving() {
        if (!cpu.resting() || !mem.resting() || !gpu.resting()) return true;
        for (Spring s : cores) if (!s.resting()) return true;
        return false;
    }

    void step(Snap s, float dt) {
        if (cores.length != s.cores.length) {
            cores = new Spring[s.cores.length];
            for (int i = 0; i < cores.length; i++) cores[i] = new Spring(260, 1);
        }
        cpu.to(s.cpu / 100);
        mem.to(s.memTotal > 0 ? s.memUsed / (float) s.memTotal : 0);
        gpu.to(Math.max(0, s.gpu) / 100);
        cpu.step(dt);
        mem.step(dt);
        gpu.step(dt);
        for (int i = 0; i < cores.length; i++) {
            cores[i].to(s.cores[i] / 100);
            cores[i].step(dt);
        }
    }

    private static float need(String id, Snap s) {
        switch (id) {
            case "memory": return s.swapTotal > 0 ? 78 : 60;
            case "gpu": return 60;
            case "network": return 84;
            case "storage": return 24 + 24 * Math.min(2, Math.max(1, s.diskName.length));
            case "apps": return 130;
            default: return 0;
        }
    }

    private static float want(String id, Snap s) {
        switch (id) {
            case "network": return 130;
            case "storage": return 26 + 26 * Math.max(1, s.diskName.length);
            case "apps": return 1000;
            default: return need(id, s);
        }
    }

    void draw(RectF area, List<String> ids, Host h, long now) {
        Snap s = h.snap;
        List<List<String>> columns = new ArrayList<>();
        List<String> column = null;
        float used = 0;
        for (String id : ids) {
            if (id.equals("gpu") && s.gpu < 0) continue;
            if (id.equals("cpu")) {
                columns.add(List.of(id));
                column = null;
                continue;
            }
            float n = need(id, s);
            if (column == null || used + SECTION_GAP + n > area.height()) {
                column = new ArrayList<>();
                columns.add(column);
                used = -SECTION_GAP;
            }
            column.add(id);
            used += SECTION_GAP + n;
        }
        if (columns.isEmpty()) return;
        float total = 0;
        for (List<String> col : columns) total += col.contains("cpu") ? 1.45f : 1;
        float unit = (area.width() - GAP * (columns.size() - 1)) / total, x = area.left;
        for (List<String> col : columns) {
            float w = unit * (col.contains("cpu") ? 1.45f : 1);
            if (col.contains("cpu")) cpu(x, area.top, x + w, area.bottom, h);
            else stack(col, x, area.top, x + w, area.bottom, h);
            x += w + GAP;
        }
    }

    private void stack(List<String> ids, float l, float top, float r, float bottom, Host h) {
        Snap s = h.snap;
        float spare = bottom - top - SECTION_GAP * (ids.size() - 1), stretch = 0;
        for (String id : ids) {
            spare -= need(id, s);
            stretch += want(id, s) - need(id, s);
        }
        float share = stretch > 0 ? Spring.clamp(spare / stretch) : 0, y = top;
        for (String id : ids) {
            float height = need(id, s) + (want(id, s) - need(id, s)) * share;
            switch (id) {
                case "memory": memory(l, y, r, s); break;
                case "gpu": graphics(l, y, r, s); break;
                case "network": network(l, y, r, y + height, h); break;
                case "storage": storage(l, y, r, y + height, s); break;
                case "apps": apps(l, y, r, y + height, s); break;
            }
            y += height + SECTION_GAP;
        }
    }

    private void head(String title, String note, int noteColor, float l, float y, float r) {
        ui.rule(l, r, y);
        ui.text(title, l, y + 17, 12, Theme.ON_VARIANT, ui.medium, Ui.LEFT);
        if (!note.isEmpty()) ui.text(note, r, y + 17, 12, noteColor, ui.medium, Ui.RIGHT);
    }

    private static int heat(float t) {
        return t >= 85 ? Theme.LOVE : t >= 72 ? Theme.GOLD : Theme.ON_VARIANT;
    }

    private static String degrees(float t) {
        return Float.isNaN(t) ? "" : Math.round(t) + " °C";
    }

    private void cpu(float l, float top, float r, float bottom, Host h) {
        Snap s = h.snap;
        head("Processor", degrees(s.tempCpu), heat(s.tempCpu), l, top, r);

        String n = String.valueOf(Math.round(Spring.clamp(cpu.value) * 100));
        float base = top + 112;
        float w = ui.text(n, l - 4, base, 112, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        ui.text("%", l + w + 2, base, 32, Theme.ON_VARIANT, ui.regular, Ui.LEFT);

        String clock = s.mhz >= 1000 ? String.format(Locale.ROOT, "%.1f GHz", s.mhz / 1000f) : s.mhz + " MHz";
        String[][] facts = {{"Clock", clock}, {"Load", String.format(Locale.ROOT, "%.2f", s.load[0])}, {"Tasks", String.valueOf(s.procs)}};
        for (int i = 0; i < facts.length; i++) {
            float y = base - 44 + i * 21;
            ui.text(facts[i][0], r - 104, y, 13, Theme.ON_VARIANT, ui.regular, Ui.LEFT);
            ui.text(facts[i][1], r, y, 13, Theme.ON_SURFACE, ui.medium, Ui.RIGHT);
        }

        float threadsTop = bottom - 50, graphTop = base + 20, graphBottom = threadsTop - 16;
        float step = (r - l) / Host.HISTORY;
        for (int i = 0; i <= 2; i++) {
            float y = graphBottom - (graphBottom - graphTop) * i / 2;
            ui.rect(l, y, r, y + 0.75f, i == 0 ? Theme.OUTLINE_VAR : Theme.CONT_HIGH);
        }
        for (int i = 0; i < h.count; i++) {
            boolean last = i == h.count - 1;
            float v = last ? cpu.value : h.at(h.cpu, i) / 100;
            float x = r - (h.count - i) * step + step * 0.3f;
            float y = graphBottom - Math.max(1, (graphBottom - graphTop) * Spring.clamp(v));
            ui.rect(x, y, x + step * 0.7f, graphBottom, last ? ui.theme.primary : Theme.mix(ui.theme.primary, Theme.BG, 0.45f));
        }

        int count = Math.max(1, cores.length), rows = count > 32 ? 2 : 1, perRow = (count + rows - 1) / rows;
        float cell = (r - l + 3) / perRow, height = (28 - 3 * (rows - 1)) / (float) rows;
        for (int i = 0; i < cores.length; i++) {
            float x = l + i % perRow * cell, y = threadsTop + i / perRow * (height + 3);
            ui.rect(x, y, x + cell - 3, y + height, Theme.CONT);
            float v = Spring.clamp(cores[i].value);
            ui.rect(x, y + height * (1 - v), x + cell - 3, y + height, v > 0.9f ? Theme.LOVE : ui.theme.primary);
        }
        String model = cleanModel(s.cpuModel), threads = s.cores.length + " threads";
        float tw = ui.text(threads, r, bottom - 4, 11.5f, Theme.ON_VARIANT, ui.regular, Ui.RIGHT);
        ui.text(ui.fit(model, 11.5f, ui.regular, r - l - tw - 12), l, bottom - 4, 11.5f, Theme.ON_VARIANT, ui.regular, Ui.LEFT);
    }

    private void figure(String big, String rest, float l, float r, float y) {
        float w = ui.text(big, l, y, 26, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        ui.text(ui.fit(rest, 13, ui.regular, r - l - w - 6), l + w + 6, y, 13, Theme.ON_VARIANT, ui.regular, Ui.LEFT);
    }

    private void memory(float l, float top, float r, Snap s) {
        head("Memory", Math.round(mem.value * 100) + "%", Theme.ON_VARIANT, l, top, r);
        figure(Theme.gb(s.memUsed), "of " + Theme.gb(s.memTotal) + " GB", l, r, top + 45);
        ui.meter(l, r, top + 55, mem.value, mem.value > 0.92f ? Theme.LOVE : ui.theme.primary);
        if (s.swapTotal > 0) {
            ui.text("Swap", l, top + 76, 12, Theme.ON_VARIANT, ui.regular, Ui.LEFT);
            ui.text(Theme.gb(s.swapUsed) + " of " + Theme.gb(s.swapTotal) + " GB", r, top + 76, 12, Theme.ON_VARIANT, ui.regular, Ui.RIGHT);
        }
    }

    private void graphics(float l, float top, float r, Snap s) {
        head("Graphics", degrees(s.tempGpu), heat(s.tempGpu), l, top, r);
        String vram = s.vramTotal > 0 ? Theme.gb(s.vramUsed) + " of " + Theme.gb(s.vramTotal) + " GB" : "";
        figure(Math.round(gpu.value * 100) + "%", vram, l, r, top + 45);
        ui.meter(l, r, top + 55, gpu.value, ui.theme.primary);
    }

    private void network(float l, float top, float r, float bottom, Host h) {
        Snap s = h.snap;
        head("Network", s.iface, Theme.ON_VARIANT, l, top, r);
        float mid = (l + r) / 2;
        rate("Down", Theme.rate(s.rx), Theme.FOAM, l, top + 44);
        rate("Up", Theme.rate(s.tx), Theme.GOLD, mid + 6, top + 44);
        float t = top + 52, height = bottom - t;
        float down = 32_000, up = 32_000;
        for (int i = 0; i < h.count; i++) {
            down = Math.max(down, h.at(h.rx, i));
            up = Math.max(up, h.at(h.tx, i));
        }
        history(h, h.rx, down, Theme.FOAM, l, t, mid - 6, t + height);
        history(h, h.tx, up, Theme.GOLD, mid + 6, t, r, t + height);
    }

    private void rate(String label, String[] v, int color, float x, float y) {
        float w = ui.text(v[0], x, y, 20, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        ui.text(v[1] + " " + label.toLowerCase(Locale.ROOT), x + w + 4, y, 11.5f, color, ui.regular, Ui.LEFT);
    }

    private void history(Host h, float[] data, float max, int color, float l, float t, float r, float b) {
        ui.rect(l, b - 0.75f, r, b, Theme.OUTLINE_VAR);
        int bars = Host.HISTORY / 2;
        float step = (r - l) / bars;
        int faded = Theme.mix(color, Theme.BG, 0.35f);
        for (int i = 0; i < Math.min(bars, h.count); i++) {
            float v = h.at(data, h.count - 1 - i) / max;
            float height = Math.max(v > 0 ? 0.75f : 0, (b - t) * v);
            float x = r - (i + 1) * step;
            ui.rect(x, b - height, x + step * 0.7f, b, i == 0 ? color : faded);
        }
    }

    private void storage(float l, float top, float r, float bottom, Snap s) {
        head("Storage", degrees(s.tempNvme), heat(s.tempNvme), l, top, r);
        int rows = Math.min(s.diskName.length, Math.max(1, (int) ((bottom - top - 22) / 23)));
        if (rows == 0) return;
        float step = (bottom - top - 22) / rows, y = top + 22;
        for (int i = 0; i < rows; i++, y += step) {
            float used = s.diskTotal[i] > 0 ? s.diskUsed[i] / (float) s.diskTotal[i] : 0;
            String free = Theme.size(s.diskTotal[i] - s.diskUsed[i]) + " free";
            float w = ui.text(free, r, y + 13, 12, Theme.ON_VARIANT, ui.regular, Ui.RIGHT);
            ui.text(ui.fit(s.diskName[i], 12, ui.medium, r - l - w - 8), l, y + 13, 12, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
            ui.rect(l, y + 18, r, y + 20.5f, Theme.CONT_HIGH);
            ui.rect(l, y + 18, l + (r - l) * used, y + 20.5f, used > 0.9f ? Theme.LOVE : Theme.ON_VARIANT);
        }
    }

    private void apps(float l, float top, float r, float bottom, Snap s) {
        head("apps".equals(s.topKind) ? "Apps" : "Processes", "", 0, l, top, r);
        float memX = r - 48;
        ui.text("Memory", memX, top + 17, 12, Theme.ON_VARIANT, ui.regular, Ui.RIGHT);
        ui.text("CPU", r, top + 17, 12, Theme.ON_VARIANT, ui.regular, Ui.RIGHT);
        int rows = Math.min(s.topName.length, (int) ((bottom - top - 24) / 25));
        if (rows <= 0) return;
        float step = Math.min(33, (bottom - top - 24) / rows), y = top + 24;
        for (int i = 0; i < rows; i++, y += step) {
            if (i > 0) ui.rect(l, y, r, y + 0.75f, Theme.CONT_HIGH);
            float base = y + step / 2 + 4.5f;
            String load = String.format(Locale.ROOT, s.topCpu[i] >= 10 ? "%.0f%%" : "%.1f%%", s.topCpu[i]);
            ui.text(load, r, base, 13, s.topCpu[i] >= 1 ? ui.theme.primary : Theme.ON_VARIANT, ui.medium, Ui.RIGHT);
            float w = ui.text(Theme.size(s.topMem[i]), memX, base, 12, Theme.ON_VARIANT, ui.regular, Ui.RIGHT);
            ui.text(ui.fit(s.topName[i], 13, ui.medium, memX - w - 8 - l), l, base, 13, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        }
    }

    static String cleanModel(String m) {
        m = m.replace("(R)", "").replace("(TM)", "").replace("(tm)", "").replace(" CPU", "").replace("Processor", "");
        int at = m.indexOf('@');
        if (at > 0) m = m.substring(0, at);
        int core = m.indexOf("-Core");
        if (core > 0 && m.lastIndexOf(' ', core) > 0) m = m.substring(0, m.lastIndexOf(' ', core));
        return m.replaceAll("\\s+", " ").trim();
    }
}
