package dev.deckmon;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Rect;
import android.os.Build;
import android.os.SystemClock;
import android.view.Choreographer;
import android.view.DisplayCutout;
import android.view.HapticFeedbackConstants;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowInsets;

import java.util.List;

final class DashboardView extends View implements Screen.Actions {
    private final Screen screen;
    private final Runnable openSettings;
    private final Runnable longPress = this::checkLongPress;
    private final Runnable redraw = this::invalidate;
    private final Choreographer.FrameCallback everyOther = t -> postInvalidateOnAnimation();
    private boolean running;
    private int cutLeft, cutRight;

    DashboardView(Context c, Runnable openSettings) {
        super(c);
        this.openSettings = openSettings;
        screen = new Screen(c.getSharedPreferences("deckmon", Context.MODE_PRIVATE), this, SystemClock.uptimeMillis());
    }

    void start() {
        screen.reload();
        running = true;
        invalidate();
    }

    void stop() {
        running = false;
        removeCallbacks(redraw);
        removeCallbacks(longPress);
        Choreographer.getInstance().removeFrameCallback(everyOther);
    }

    void setLost(boolean lost) {
        screen.setLost(lost, SystemClock.uptimeMillis());
        invalidate();
    }

    boolean isLost() {
        return screen.isLost();
    }

    @Override
    protected void onSizeChanged(int w, int h, int oldW, int oldH) {
        fit(w, h);
        if (Build.VERSION.SDK_INT >= 29) setSystemGestureExclusionRects(List.of(new Rect(0, 0, w, h)));
    }

    @Override
    public WindowInsets onApplyWindowInsets(WindowInsets in) {
        DisplayCutout cut = Build.VERSION.SDK_INT >= 28 ? in.getDisplayCutout() : null;
        cutLeft = cut == null ? 0 : cut.getSafeInsetLeft();
        cutRight = cut == null ? 0 : cut.getSafeInsetRight();
        fit(getWidth(), getHeight());
        invalidate();
        return super.onApplyWindowInsets(in);
    }

    private void fit(int w, int h) {
        if (w > 0 && h > 0) screen.resize(w, h, cutLeft, cutRight);
    }

    @Override
    protected void onDraw(Canvas c) {
        long now = SystemClock.uptimeMillis(), wall = System.currentTimeMillis();
        screen.draw(c, now, wall);
        removeCallbacks(redraw);
        if (!running) return;
        long wait = screen.nextFrame(now, wall);
        if (wait > 0) {
            postDelayed(redraw, wait);
        } else if (Battery.plugged || Battery.level < 0 || screen.touched(now)) {
            postInvalidateOnAnimation();
        } else {
            Choreographer.getInstance().removeFrameCallback(everyOther);
            Choreographer.getInstance().postFrameCallback(everyOther);
        }
    }

    @Override
    public boolean onTouchEvent(MotionEvent e) {
        int action = e.getActionMasked();
        long now = SystemClock.uptimeMillis();
        screen.touch(action, e.getX(), e.getY(), now);
        if (action == MotionEvent.ACTION_DOWN) {
            removeCallbacks(longPress);
            postDelayed(longPress, 600);
        } else if (action != MotionEvent.ACTION_MOVE) {
            removeCallbacks(longPress);
        }
        invalidate();
        return true;
    }

    private void checkLongPress() {
        screen.longPress(SystemClock.uptimeMillis());
    }

    @Override
    public void command(Host h, String cmd) {
        if (DeckService.instance != null) DeckService.instance.command(h, cmd);
    }

    @Override
    public void setPrimary(String name) {
        if (DeckService.instance != null) DeckService.instance.setPrimary(name);
    }

    @Override
    public void openSettings() {
        openSettings.run();
    }

    @Override
    public void tick() {
        performHapticFeedback(HapticFeedbackConstants.VIRTUAL_KEY);
    }
}
