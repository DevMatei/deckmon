package dev.deckmon;

import android.graphics.Path;
import android.graphics.RectF;

import java.util.Locale;

final class MusicPage {
    static final int SHUFFLE = 0, PREV = 1, PLAY = 2, NEXT = 3, LOOP = 4, SPEAKER = 5, NONE = -1;
    private static final float MARGIN = 14, ROW = 40;
    private static final int[] KEYS = {PREV, PLAY, NEXT, SHUFFLE, LOOP};

    private final Ui ui;
    private final RectF[] buttons = new RectF[6];
    private final Spring[] press = new Spring[6];
    private final Path path = new Path();
    private int pressed = NONE;

    MusicPage(Ui ui) {
        this.ui = ui;
        for (int i = 0; i < 6; i++) {
            buttons[i] = new RectF();
            press[i] = new Spring(700, 0.7f);
        }
    }

    void begin() {
        for (RectF b : buttons) b.setEmpty();
    }

    void press(int b) {
        pressed = b;
    }

    int hit(float x, float y) {
        int best = NONE;
        float bestDist = Float.MAX_VALUE;
        for (int i = 0; i < 6; i++) {
            RectF b = buttons[i];
            if (b.isEmpty()) continue;
            float dx = Math.max(0, Math.max(b.left - x, x - b.right)), dy = Math.max(0, Math.max(b.top - y, y - b.bottom));
            float d = Math.max(dx, dy);
            if (d <= MARGIN && d < bestDist) {
                bestDist = d;
                best = i;
            }
        }
        return best;
    }

    RectF button(int b) {
        return buttons[b];
    }

    boolean moving() {
        if (pressed != NONE) return true;
        for (Spring s : press) if (!s.resting()) return true;
        return false;
    }

    void step(float dt) {
        for (int i = 0; i < 6; i++) {
            press[i].to(pressed == i ? 0.92f : 1);
            press[i].step(dt);
        }
    }

    static void tap(int button, Host h, Toggle.Sender out, long now) {
        switch (button) {
            case PREV:
                out.send("prev");
                break;
            case NEXT:
                out.send("next");
                break;
            case PLAY: {
                boolean on = !"on".equals(h.playing.shown());
                h.playing.ask(on ? "on" : "off", on ? "play" : "pause", out, now);
                break;
            }
            case SHUFFLE: {
                boolean on = !"on".equals(h.shuffle.shown());
                h.shuffle.ask(on ? "on" : "off", on ? "shuffle_on" : "shuffle_off", out, now);
                break;
            }
            case LOOP: {
                String at = h.loop.shown();
                String next = Media.NONE.equals(at) ? Media.PLAYLIST : Media.PLAYLIST.equals(at) ? Media.TRACK : Media.NONE;
                h.loop.ask(next, "loop_" + next.toLowerCase(Locale.ROOT), out, now);
                break;
            }
            case SPEAKER: {
                boolean on = !"on".equals(h.speaker.shown());
                h.speaker.ask(on ? "on" : "off", on ? "speaker_on" : "speaker_off", out, now);
                break;
            }
        }
    }

    void draw(RectF r, Host h, long now) {
        Media m = h.media;
        if (m == null) {
            ui.rule(r.left, r.right, r.top);
            ui.text("Music", r.left, r.top + 17, 12, Theme.ON_VARIANT, ui.medium, Ui.LEFT);
            ui.text("Nothing playing", r.left, r.top + 58, 34, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
            if (h.audioReady) speaker(h, r.left, r.right, r.bottom - ROW);
            return;
        }
        if (r.width() > 560) large(r, h, m, now);
        else small(r, h, m, now);
    }

    private void cover(Host h, float l, float t, float size) {
        if (h.hasArt()) {
            ui.image(h.art, l + size / 2, t + size / 2, size);
            return;
        }
        ui.rect(l, t, l + size, t + size, Theme.CONT);
        ui.text(initial(h.media.title), l + size / 2, t + size * 0.64f, size * 0.42f, Theme.OUTLINE_VAR, ui.medium, Ui.CENTER);
    }

    private static String initial(String title) {
        return title.isEmpty() ? "" : title.substring(0, title.offsetByCodePoints(0, 1)).toUpperCase(Locale.ROOT);
    }

    private void large(RectF r, Host h, Media m, long now) {
        float art = r.height(), l = r.left + art + 30, right = r.right, w = right - l;
        cover(h, r.left, r.top, art);

        ui.rule(l, right, r.top);
        ui.text(ui.fit(m.player, 12, ui.medium, w * 0.6f), l, r.top + 17, 12, Theme.ON_VARIANT, ui.medium, Ui.LEFT);

        float bottom = r.bottom;
        if (h.audioReady) {
            speaker(h, l, right, bottom - ROW);
            bottom -= ROW;
        }
        float size = 44;
        while (size > 32 && ui.measure(m.title, size, ui.medium) > w) size -= 1;
        String first = m.title, second = "";
        if (ui.measure(first, size, ui.medium) > w) {
            int at = split(first, size, w);
            second = first.substring(at).trim();
            first = first.substring(0, at).trim();
        }
        float y = r.top + 26 + size;
        ui.text(ui.fit(first, size, ui.medium, w), l - 2, y, size, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        if (!second.isEmpty()) {
            y += size * 1.1f;
            ui.text(ui.fit(second, size, ui.medium, w), l - 2, y, size, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        }
        ui.text(ui.fit(m.artist, 18, ui.regular, w), l, y + 26, 18, ui.theme.primary, ui.regular, Ui.LEFT);

        progress(m, l, right, bottom - 68 - 18, 26, now);
        keys(h, m, l, right, bottom - 68, 68, 1);
    }

    private int split(String s, float size, float w) {
        int best = 0;
        for (int i = s.indexOf(' '); i > 0; i = s.indexOf(' ', i + 1)) {
            if (ui.measure(s.substring(0, i), size, ui.medium) > w) break;
            best = i;
        }
        if (best > 0) return best;
        int end = s.length();
        while (end > 1 && ui.measure(s.substring(0, end), size, ui.medium) > w) end = s.offsetByCodePoints(end, -1);
        return end;
    }

    private void small(RectF r, Host h, Media m, long now) {
        float l = r.left, w = r.width(), y = r.top, art = Math.min(w, r.height() - 158);
        if (art > 50) {
            cover(h, l, y, art);
            y += art;
        }
        ui.text(ui.fit(m.title, 20, ui.medium, w), l, y + 27, 20, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        ui.text(ui.fit(m.artist, 13, ui.regular, w), l, y + 46, 13, ui.theme.primary, ui.regular, Ui.LEFT);
        progress(m, l, r.right, r.bottom - 50 - 16, 18, now);
        keys(h, m, l, r.right, r.bottom - 50, 50, 0.75f);
    }

    private void progress(Media m, float l, float r, float y, float size, long now) {
        if (m.lengthMs <= 0) return;
        long at = m.position(now);
        float w = ui.text(time(at), l, y - 10, size, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        ui.text("of " + time(m.lengthMs), l + w + 6, y - 10, size / 2, Theme.ON_VARIANT, ui.regular, Ui.LEFT);
        ui.meter(l, r, y, at / (float) m.lengthMs, ui.theme.primary);
    }

    private void keys(Host h, Media m, float l, float r, float top, float height, float k) {
        float cell = (r - l) / 5, cy = top + height / 2;
        ui.rule(l, r, top);
        for (int i = 0; i < 5; i++) {
            buttons[KEYS[i]].set(l + i * cell, top, l + (i + 1) * cell, top + height);
            if (pressed == KEYS[i]) ui.rect(l + i * cell, top + 0.75f, l + (i + 1) * cell, top + height, Theme.CONT_HIGH);
            if (i > 0) ui.rect(l + i * cell, top, l + i * cell + 0.75f, top + height, Theme.OUTLINE_VAR);
        }
        if (!m.shuffleKnown) buttons[SHUFFLE].setEmpty();
        if (m.loop.isEmpty()) buttons[LOOP].setEmpty();

        int ink = Theme.ON_SURFACE;
        RectF b = frame(PLAY);
        float cx = b.centerX(), u = 14 * k;
        if ("on".equals(h.playing.shown())) {
            ui.rect(cx - u * 0.8f, cy - u, cx - u * 0.25f, cy + u, ink);
            ui.rect(cx + u * 0.25f, cy - u, cx + u * 0.8f, cy + u, ink);
        } else {
            triangle(cx - u * 0.75f, cx + u, cy, u, ink);
        }
        ui.c.restore();
        for (int i : new int[]{PREV, NEXT}) {
            b = frame(i);
            int d = i == NEXT ? 1 : -1;
            cx = b.centerX();
            u = 10 * k;
            triangle(cx - d * u, cx + d * u * 0.7f, cy, u, ink);
            float x = cx + d * u * 0.95f;
            ui.rect(x - 1.5f * k, cy - u, x + 1.5f * k, cy + u, ink);
            ui.c.restore();
        }
        if (m.shuffleKnown) {
            b = frame(SHUFFLE);
            shuffleIcon(b.centerX(), cy, option(b, "on".equals(h.shuffle.shown())));
            ui.c.restore();
        }
        if (!m.loop.isEmpty()) {
            String mode = h.loop.shown();
            b = frame(LOOP);
            loopIcon(b.centerX(), cy, option(b, !Media.NONE.equals(mode)), Media.TRACK.equals(mode));
            ui.c.restore();
        }
    }

    private RectF frame(int b) {
        RectF r = buttons[b];
        ui.c.save();
        ui.c.scale(press[b].value, press[b].value, r.centerX(), r.centerY());
        return r;
    }

    private int option(RectF b, boolean active) {
        if (active) ui.rect(b.left + 0.75f, b.bottom - 4, b.right, b.bottom, ui.theme.primary);
        return active ? ui.theme.primary : Theme.ON_VARIANT;
    }

    private void stroke(int color) {
        ui.line.setColor(color);
        ui.line.setStrokeWidth(2);
        ui.c.drawPath(path, ui.line);
    }

    private void shuffleIcon(float x, float y, int color) {
        path.reset();
        for (int d = -1; d <= 1; d += 2) {
            path.moveTo(x - 9, y + 5 * d);
            path.lineTo(x - 5.5f, y + 5 * d);
            path.cubicTo(x - 1, y + 5 * d, x + 0.5f, y - 5 * d, x + 5, y - 5 * d);
            path.lineTo(x + 9, y - 5 * d);
            path.moveTo(x + 6, y - 5 * d - 3);
            path.lineTo(x + 9, y - 5 * d);
            path.lineTo(x + 6, y - 5 * d + 3);
        }
        stroke(color);
    }

    private void loopIcon(float x, float y, int color, boolean one) {
        path.reset();
        path.moveTo(x - 9, y + 0.5f);
        path.lineTo(x - 9, y - 1.5f);
        path.quadTo(x - 9, y - 6, x - 4.5f, y - 6);
        path.lineTo(x + 8, y - 6);
        path.moveTo(x + 5, y - 9);
        path.lineTo(x + 8, y - 6);
        path.lineTo(x + 5, y - 3);
        path.moveTo(x + 9, y - 0.5f);
        path.lineTo(x + 9, y + 1.5f);
        path.quadTo(x + 9, y + 6, x + 4.5f, y + 6);
        path.lineTo(x - 8, y + 6);
        path.moveTo(x - 5, y + 3);
        path.lineTo(x - 8, y + 6);
        path.lineTo(x - 5, y + 9);
        stroke(color);
        if (one) ui.text("1", x, y + 3.2f, 9, color, ui.bold, Ui.CENTER);
    }

    private void speaker(Host h, float l, float r, float top) {
        boolean on = "on".equals(h.speaker.shown());
        buttons[SPEAKER].set(l, top, r, top + ROW);
        if (pressed == SPEAKER) ui.rect(l, top, r, top + ROW, Theme.CONT_HIGH);
        ui.rule(l, r, top);
        ui.text("Play sound on this phone", l, top + 26, 14, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        ui.text(on ? "On" : "Off", r, top + 26, 14, on ? ui.theme.primary : Theme.ON_VARIANT, ui.medium, Ui.RIGHT);
    }

    private void triangle(float base, float tip, float cy, float u, int color) {
        path.reset();
        path.moveTo(tip, cy);
        path.lineTo(base, cy - u);
        path.lineTo(base, cy + u);
        path.close();
        ui.fill.setColor(color);
        ui.c.drawPath(path, ui.fill);
    }

    private static String time(long ms) {
        long t = ms / 1000;
        return t / 60 + ":" + (t % 60 < 10 ? "0" : "") + t % 60;
    }
}
