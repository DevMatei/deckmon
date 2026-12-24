package dev.deckmon;

import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import android.graphics.RectF;
import android.graphics.Bitmap;
import android.graphics.Typeface;

final class Ui {
    static final Paint.Align LEFT = Paint.Align.LEFT, CENTER = Paint.Align.CENTER, RIGHT = Paint.Align.RIGHT;

    final Typeface regular = Theme.weight(400), medium = Theme.weight(500), bold = Theme.weight(700);
    final Paint fill = new Paint(Paint.ANTI_ALIAS_FLAG), line = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint type = Theme.textPaint();
    private final RectF box = new RectF();
    private final Rect crop = new Rect();

    Canvas c;
    Theme theme;
    float w, h;

    Ui() {
        line.setStyle(Paint.Style.STROKE);
        line.setStrokeCap(Paint.Cap.ROUND);
        line.setStrokeJoin(Paint.Join.ROUND);
        fill.setFilterBitmap(true);
    }

    private void style(float size, Typeface face) {
        type.setTextSize(size);
        type.setTypeface(face);
        type.setLetterSpacing(size >= 60 ? -0.045f : size >= 24 ? -0.02f : 0);
    }

    float text(String s, float x, float y, float size, int color, Typeface face, Paint.Align align) {
        style(size, face);
        type.setColor(color);
        type.setTextAlign(align);
        c.drawText(s, x, y, type);
        return type.measureText(s);
    }

    float measure(String s, float size, Typeface face) {
        style(size, face);
        return type.measureText(s);
    }

    String fit(String s, float size, Typeface face, float max) {
        if (measure(s, size, face) <= max) return s;
        int n = type.breakText(s, true, Math.max(0, max - type.measureText("…")), null);
        return s.substring(0, n).trim() + "…";
    }

    void rect(float l, float t, float r, float b, int color) {
        fill.setColor(color);
        c.drawRect(l, t, r, b, fill);
    }

    void rule(float l, float r, float y) {
        rect(l, y, r, y + 0.75f, Theme.OUTLINE_VAR);
    }

    void meter(float l, float r, float y, float value, int color) {
        rect(l, y, r, y + 4, Theme.CONT_HIGH);
        rect(l, y, l + (r - l) * Spring.clamp(value), y + 4, color);
    }

    void image(Bitmap b, float cx, float cy, float size) {
        int side = Math.min(b.getWidth(), b.getHeight());
        int x = (b.getWidth() - side) / 2, y = (b.getHeight() - side) / 2;
        crop.set(x, y, x + side, y + side);
        box.set(cx - size / 2, cy - size / 2, cx + size / 2, cy + size / 2);
        fill.setAlpha(255);
        c.drawBitmap(b, crop, box, fill);
    }
}
