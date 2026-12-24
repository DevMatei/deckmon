package dev.deckmon;

import android.graphics.Bitmap;
import android.graphics.Color;

final class Cover {
    private static final int SAMPLE = 48, HUES = 24;

    final int base, accent;

    private Cover(int base, int accent) {
        this.base = base;
        this.accent = accent;
    }

    static Cover of(Bitmap art) {
        Bitmap s = Bitmap.createScaledBitmap(art, SAMPLE, SAMPLE, true);
        int[] px = new int[SAMPLE * SAMPLE];
        s.getPixels(px, 0, SAMPLE, 0, 0, SAMPLE, SAMPLE);
        if (s != art) s.recycle();

        float[] hsv = new float[3], weight = new float[HUES], sat = new float[HUES];
        for (int c : px) {
            Color.colorToHSV(c, hsv);
            float w = hsv[1] * hsv[1] * hsv[2];
            if (hsv[1] < 0.15f || hsv[2] < 0.12f) continue;
            int bin = (int) (hsv[0] / 360 * HUES) % HUES;
            weight[bin] += w;
            sat[bin] += w * hsv[1];
        }
        int main = peak(weight, -1), second = peak(weight, main);
        float total = 0;
        for (float w : weight) total += w;
        if (total < 0.012f * px.length) return new Cover(0xFF808080, 0xFFE6E6E6);

        float baseSat = Math.min(0.75f, sat[main] / weight[main]);
        int base = hsv(main, baseSat, 0.7f);
        boolean two = weight[second] > 0.12f * weight[main];
        int hue = two ? second : main;
        return new Cover(base, hsv(hue, Math.min(0.5f, sat[hue] / weight[hue]), 1));
    }

    private static int hsv(int bin, float s, float v) {
        return Color.HSVToColor(new float[]{(bin + 0.5f) * 360 / HUES, s, v});
    }

    private static int peak(float[] w, int not) {
        int best = 0;
        float top = -1;
        for (int i = 0; i < HUES; i++) {
            if (not >= 0) {
                int d = Math.abs(i - not);
                if (Math.min(d, HUES - d) < 3) continue;
            }
            float v = w[i] + 0.4f * (w[(i + 1) % HUES] + w[(i + HUES - 1) % HUES]);
            if (v > top && w[i] > 0) {
                top = v;
                best = i;
            }
        }
        return best;
    }
}
