package dev.deckmon;

import android.content.SharedPreferences;
import android.graphics.Canvas;
import android.graphics.RectF;
import android.view.MotionEvent;

import java.text.SimpleDateFormat;
import java.util.ArrayList;
import java.util.Date;
import java.util.List;
import java.util.Locale;

final class Screen {
    interface Actions {
        void command(Host h, String cmd);

        void setPrimary(String name);

        void openSettings();

        void tick();
    }

    private static final long DIM_AFTER = 10 * 60_000, LONG_PRESS = 550;
    private static final float PAD = 26, NOTCH_GAP = 14, HEAD = 46, FOOT = 26, OTHERS = 30;

    private final SharedPreferences prefs;
    private final Actions actions;
    private final Ui ui = new Ui();
    private final StatsPage stats = new StatsPage(ui);
    private final MusicPage music = new MusicPage(ui);
    private final SimpleDateFormat clock = new SimpleDateFormat("HH:mm", Locale.getDefault());
    private final SimpleDateFormat date = new SimpleDateFormat("EEEE d MMMM", Locale.getDefault());

    private float left = PAD, right = PAD;
    private float scale = 1, driftX, driftY;
    private int seed, tone = 0xFF808080;
    private final Fade accent = new Fade(), base = new Fade();
    private boolean followArt, jumpToMusic;
    private final Spring tint = new Spring(10, 1), dim = new Spring(8, 1);

    private final List<List<String>> pages = new ArrayList<>();
    private final Spring slide = new Spring(260, 0.9f);
    private int page;
    private boolean wasPlaying;
    private long silentSince = -10_000;

    private long lastDraw, lastTouch;
    private boolean lost;
    private long lostAt;

    private final List<RectF> otherRects = new ArrayList<>();
    private final List<String> otherNames = new ArrayList<>();
    private Host shown;

    Screen(SharedPreferences prefs, Actions actions, long now) {
        this.prefs = prefs;
        this.actions = actions;
        lastTouch = now;
        reload();
    }

    void resize(int w, int h, int cutLeft, int cutRight) {
        scale = Math.min(h / 400f, w / 780f);
        ui.w = w / scale;
        ui.h = h / scale;
        left = cutLeft > 0 ? cutLeft / scale + NOTCH_GAP : PAD;
        right = cutRight > 0 ? cutRight / scale + NOTCH_GAP : PAD;
    }

    void reload() {
        seed = Theme.SEEDS[prefs.getInt("seed", 0) % Theme.SEEDS.length];
        followArt = prefs.getBoolean("artTheme", true);
        jumpToMusic = prefs.getBoolean("autoMusic", true);
        Layout layout = Layout.load(prefs);
        pages.clear();
        for (int p = 1; p <= 2; p++) if (!layout.tiles(p).isEmpty()) pages.add(layout.tiles(p));
        page = Math.max(0, Math.min(prefs.getInt("page", 0), pages.size() - 1));
        slide.jump(page);
        lastDraw = 0;
    }

    void setLost(boolean v, long now) {
        if (v && !lost) lostAt = now;
        lost = v;
    }

    boolean isLost() {
        return lost;
    }

    long nextFrame(long now, long wall) {
        boolean live = shown != null && (shown.online || lost) && shown.snap != null;
        boolean moving = !dim.resting() || live && (!slide.resting() || !tint.resting() || accent.moving || base.moving || stats.moving()
                || musicVisible() && music.moving() || waiting(shown) || down);
        if (moving) return 0;
        boolean progress = live && musicVisible() && shown.media != null && shown.media.playing;
        return progress ? 250 - wall % 250 : 1000 - wall % 1000;
    }

    boolean touched(long now) {
        return down || !slide.resting() || now - lastTouch < 1500;
    }

    private static boolean waiting(Host h) {
        return h.playing.waiting() || h.shuffle.waiting() || h.loop.waiting() || h.speaker.waiting();
    }

    private boolean musicVisible() {
        for (int i = 0; i < pages.size(); i++) {
            if (pages.get(i).contains("media") && Math.abs(i - slide.value) < 0.5f) return true;
        }
        return false;
    }

    private static final class Fade {
        private float r = -1, g, b;
        boolean moving;

        int step(int to, float dt) {
            float tr = to >> 16 & 255, tg = to >> 8 & 255, tb = to & 255;
            moving = r >= 0 && Math.abs(tr - r) + Math.abs(tg - g) + Math.abs(tb - b) > 1.5f;
            float k = moving ? 1 - (float) Math.exp(-dt * 3.2) : 1;
            if (r < 0) r = g = b = 0;
            r += (tr - r) * k;
            g += (tg - g) * k;
            b += (tb - b) * k;
            return 0xFF000000 | Math.round(r) << 16 | Math.round(g) << 8 | Math.round(b);
        }
    }

    private void colours(Host h, float dt) {
        Cover cover = followArt && h != null && h.online && h.hasArt() ? h.cover : null;
        tint.to(cover != null ? 1 : 0);
        tint.step(dt);
        int primary = accent.step(cover != null ? cover.accent : seed, dt);
        if (cover != null) tone = cover.base;
        int back = base.step(tone, dt);
        if (ui.theme == null || ui.theme.primary != primary) ui.theme = new Theme(primary);
        Theme.tint(back, Spring.clamp(tint.value));
    }

    void draw(Canvas c, long now, long wall) {
        long since = now - lastDraw;
        float dt = lastDraw == 0 || since > 200 ? 0.016f : Math.min(0.05f, since / 1000f);
        lastDraw = now;
        driftX = (float) Math.sin(wall / 420_000.0 * 2 * Math.PI) * 7;
        driftY = (float) Math.sin(wall / 660_000.0 * 2 * Math.PI + 1.3) * 5;

        Host h = shown = Hub.primaryHost();
        ui.c = c;
        colours(h, dt);
        c.drawColor(Theme.BG);
        c.save();
        c.scale(scale, scale);
        boolean idle = h == null || h.snap == null || !h.online && !lost;
        c.translate(driftX, driftY);
        music.begin();
        boolean others = false;
        for (Host o : Hub.hosts.values()) others |= o != h;
        if (idle) standby(h, wall);
        else dashboard(h, others, now, wall, dt);
        others(h, others);
        c.restore();

        dim.to(now - lastTouch > DIM_AFTER ? 0.5f : 0);
        dim.step(dt);
        if (dim.value > 0.005f) c.drawColor(Theme.alpha(0xFF000000, Spring.clamp(dim.value)));
        if (lost) {
            c.save();
            c.scale(scale, scale);
            offline(h, now);
            c.restore();
        }
    }

    private void dashboard(Host h, boolean others, long now, long wall, float dt) {
        Toggle.Sender out = cmd -> actions.command(h, cmd);
        h.playing.tick(out, now);
        h.shuffle.tick(out, now);
        h.loop.tick(out, now);
        h.speaker.tick(out, now);

        boolean playing = h.media != null && h.media.playing;
        if (!playing && wasPlaying) silentSince = now;
        if (playing && !wasPlaying && !down && now - silentSince > 4000 && now - lastTouch > 5000) {
            for (int i = 0; jumpToMusic && i < pages.size(); i++) if (pages.get(i).contains("media")) go(i, 0);
            lastTouch = now;
        }
        wasPlaying = playing;

        stats.step(h.snap, dt);
        music.step(dt);
        slide.step(dt);
        header(h, now, wall);
        RectF body = new RectF(left, PAD + HEAD, ui.w - right, ui.h - FOOT - (others ? OTHERS : 0));
        for (int i = 0; i < pages.size(); i++) {
            float off = i - slide.value;
            if (Math.abs(off) >= 0.999f) continue;
            float x = off * (ui.w + 20);
            ui.c.save();
            ui.c.translate(x, 0);
            page(pages.get(i), body, h, now);
            ui.c.restore();
        }
        if (pages.size() > 1) {
            float x = ui.w / 2 - 12 * pages.size();
            for (int i = 0; i < pages.size(); i++) {
                float k = Spring.clamp(1 - Math.abs(i - slide.value));
                ui.rect(x + i * 24 + 2, ui.h - 13, x + i * 24 + 22, ui.h - 11, Theme.mix(Theme.OUTLINE_VAR, Theme.ON_VARIANT, k));
            }
        }
    }

    private void page(List<String> ids, RectF body, Host h, long now) {
        if (!ids.contains("media")) {
            stats.draw(body, ids, h, now);
            return;
        }
        if (ids.size() == 1) {
            music.draw(body, h, now);
            return;
        }
        List<String> rest = new ArrayList<>(ids);
        rest.remove("media");
        float split = body.right - body.width() * 0.34f;
        stats.draw(new RectF(body.left, body.top, split - 30, body.bottom), rest, h, now);
        music.draw(new RectF(split, body.top, body.right, body.bottom), h, now);
    }

    private void header(Host h, long now, long wall) {
        float y = PAD + 25, r = ui.w - right;
        float w = ui.text(clock.format(new Date(wall)), r, y, 28, Theme.ON_SURFACE, ui.medium, Ui.RIGHT);
        float end = battery(r - w - 22, y);
        float n = ui.text(ui.fit(h.name, 28, ui.medium, end - left - 200), left, y, 28, Theme.ON_SURFACE, ui.medium, Ui.LEFT);
        boolean steady = h.linked || now - h.droppedAt < 2000;
        String state = steady ? "up " + Theme.uptime(h.snap.uptime) : "reconnecting";
        ui.text(state, left + n + 14, y, 14, steady ? Theme.ON_VARIANT : Theme.GOLD, ui.regular, Ui.LEFT);
    }

    private float battery(float r, float y) {
        if (Battery.level < 0) return r;
        int color = Battery.low() ? Theme.LOVE : Theme.ON_VARIANT;
        String s = "Phone " + Battery.level + "%", e = Battery.estimate();
        return r - ui.text(e.isEmpty() ? s : s + ", " + e, r, y, 14, color, ui.regular, Ui.RIGHT);
    }

    private void others(Host main, boolean any) {
        otherRects.clear();
        otherNames.clear();
        if (!any) return;
        float x = left, y = ui.h - FOOT - 8;
        for (Host o : Hub.hosts.values()) {
            if (o == main) continue;
            String detail = "off";
            if (o.online && o.snap != null) {
                Snap s = o.snap;
                detail = Math.round(s.cpu) + "% CPU, " + (s.memTotal > 0 ? Math.round(100f * s.memUsed / s.memTotal) : 0) + "% memory";
            }
            float w = ui.measure(o.name, 13, ui.medium) + ui.measure(detail, 13, ui.regular) + 8;
            if (x + w > ui.w - right) break;
            float n = ui.text(o.name, x, y, 13, o.online ? Theme.ON_SURFACE : Theme.OUTLINE, ui.medium, Ui.LEFT);
            ui.text(detail, x + n + 8, y, 13, o.online ? Theme.ON_VARIANT : Theme.OUTLINE, ui.regular, Ui.LEFT);
            otherRects.add(new RectF(x - 12, y - 28, x + w + 12, y + 20));
            otherNames.add(o.name);
            x += w + 34;
        }
    }

    private void standby(Host h, long wall) {
        float cx = ui.w / 2, y = ui.h * 0.5f;
        Date now = new Date(wall);
        ui.text(clock.format(now), cx, y, 132, Theme.ON_SURFACE, ui.medium, Ui.CENTER);
        ui.text(date.format(now), cx, y + 38, 18, Theme.ON_VARIANT, ui.regular, Ui.CENTER);
        String name = h != null ? h.name : Hub.primary;
        ui.text(name.isEmpty() ? "Looking for computers on this network" : name + " is off", cx, y + 78, 14, Theme.OUTLINE, ui.regular, Ui.CENTER);
        battery(ui.w - right, PAD + 25);
    }

    private void offline(Host h, long now) {
        float k = Spring.clamp((now - lostAt) / 250f);
        ui.rect(0, 0, ui.w, ui.h, Theme.alpha(Theme.BG, 0.94f * k));
        String name = h != null ? h.name : "Computer";
        ui.text(name + " went offline", ui.w / 2, ui.h / 2, 28, Theme.alpha(Theme.ON_SURFACE, k), ui.medium, Ui.CENTER);
        ui.text("Turning the screen off", ui.w / 2, ui.h / 2 + 26, 14, Theme.alpha(Theme.ON_VARIANT, k), ui.regular, Ui.CENTER);
    }

    private void go(int p, float velocity) {
        page = p;
        slide.target = p;
        slide.velocity = velocity;
        prefs.edit().putInt("page", p).apply();
    }

    private boolean down, dragging, moved, longFired;
    private int button = MusicPage.NONE;
    private Host buttonHost;
    private float startX, startY, startSlide, lastX, speed;
    private long downAt, lastMove;

    void touch(int action, float px, float py, long now) {
        float x = px / scale - driftX, y = py / scale - driftY;
        switch (action) {
            case MotionEvent.ACTION_DOWN:
                lastTouch = now;
                down = true;
                dragging = moved = longFired = false;
                startX = lastX = x;
                startY = y;
                speed = 0;
                downAt = lastMove = now;
                button = musicVisible() && slide.resting() ? music.hit(x, y) : MusicPage.NONE;
                buttonHost = shown;
                music.press(button);
                break;
            case MotionEvent.ACTION_MOVE:
                if (!down) return;
                drag(x, y, now);
                break;
            case MotionEvent.ACTION_UP:
                if (!down) return;
                down = false;
                music.press(MusicPage.NONE);
                if (dragging) settle(now);
                else if (button != MusicPage.NONE) tapButton(now);
                else if (!moved && !longFired && !tapPages(x, y)) tapOther(x, y);
                break;
            case MotionEvent.ACTION_CANCEL:
                down = false;
                music.press(MusicPage.NONE);
                if (dragging) settle(now);
                break;
        }
    }

    boolean longPress(long now) {
        if (!down || dragging || moved || longFired || button != MusicPage.NONE || now - downAt < LONG_PRESS) return false;
        longFired = true;
        actions.openSettings();
        return true;
    }

    private void drag(float x, float y, long now) {
        float dx = x - startX, dy = y - startY;
        if (Math.hypot(dx, dy) > 10) moved = true;
        float needed = button == MusicPage.NONE ? 8 : 28;
        if (!dragging && pages.size() > 1 && Math.abs(dx) > needed && Math.abs(dx) > Math.abs(dy)) {
            dragging = true;
            button = MusicPage.NONE;
            music.press(MusicPage.NONE);
            startX = lastX = x;
            startSlide = slide.value;
        }
        if (dragging) {
            float p = startSlide - (x - startX) / ui.w, last = pages.size() - 1;
            if (p < 0) p *= 0.3f;
            if (p > last) p = last + (p - last) * 0.3f;
            slide.jump(p);
            if (now > lastMove) {
                float v = -(x - lastX) / ui.w / ((now - lastMove) / 1000f);
                speed += (v - speed) * 0.5f;
            }
        }
        lastX = x;
        lastMove = now;
    }

    private void settle(long now) {
        dragging = false;
        if (now - lastMove > 120) speed = 0;
        int to = page;
        float moved = slide.value - page;
        if (Math.abs(speed) > 0.35f ? speed > 0 : moved > 0.12f) to++;
        if (Math.abs(speed) > 0.35f ? speed < 0 : moved < -0.12f) to--;
        go(Math.max(0, Math.min(pages.size() - 1, to)), speed);
    }

    private void tapButton(long now) {
        Host h = buttonHost;
        if (h == null || !h.online) return;
        MusicPage.tap(button, h, cmd -> actions.command(h, cmd), now);
        actions.tick();
    }

    private boolean tapPages(float x, float y) {
        if (pages.size() < 2 || y < ui.h - FOOT - 8 || Math.abs(x - ui.w / 2) > 70) return false;
        go((page + 1) % pages.size(), 0);
        return true;
    }

    private void tapOther(float x, float y) {
        for (int i = 0; i < otherRects.size(); i++) {
            if (otherRects.get(i).contains(x, y)) {
                actions.setPrimary(otherNames.get(i));
                return;
            }
        }
    }

    RectF buttonOnScreen(int b) {
        RectF r = music.button(b);
        return new RectF((r.left + driftX) * scale, (r.top + driftY) * scale, (r.right + driftX) * scale, (r.bottom + driftY) * scale);
    }
}
