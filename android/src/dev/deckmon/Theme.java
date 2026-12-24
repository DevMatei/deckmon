package dev.deckmon;

import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Typeface;
import android.os.Build;

import java.util.Locale;

final class Theme {
    static int BG = 0xFF1C1A2B;
    static int SURFACE = 0xFF232136;
    static int CONT_LOW = 0xFF272439;
    static int CONT = 0xFF2A273F;
    static int CONT_HIGH = 0xFF332F4A;
    static int CONT_HIGHEST = 0xFF3D3956;
    static int ON_SURFACE = 0xFFE0DEF4;
    static int ON_VARIANT = 0xFF908CAA;
    static int OUTLINE = 0xFF6E6A86;
    static int OUTLINE_VAR = 0xFF44415A;

    private static final int[] BASE = {BG, SURFACE, CONT_LOW, CONT, CONT_HIGH, CONT_HIGHEST, ON_SURFACE, ON_VARIANT, OUTLINE, OUTLINE_VAR};
    private static int tintSeed;
    private static float tintK = -1;

    static void tint(int seed, float k) {
        if (seed == tintSeed && Math.abs(k - tintK) < 0.002f) return;
        tintSeed = seed;
        tintK = k;
        float[] sh = new float[3], b = new float[3];
        Color.colorToHSV(seed, sh);
        float strength = Math.min(1, sh[1] * 1.8f);
        int[] out = new int[BASE.length];
        for (int i = 0; i < BASE.length; i++) {
            Color.colorToHSV(BASE[i], b);
            b[0] = sh[0];
            b[1] = Math.min(0.55f, b[1] * 1.2f + 0.05f) * strength;
            if (BASE[i] == BASE[7] || BASE[i] == BASE[8]) b[2] = Math.min(1, b[2] * 1.2f);
            out[i] = k <= 0 ? BASE[i] : mix(BASE[i], Color.HSVToColor(b), k);
        }
        BG = out[0]; SURFACE = out[1]; CONT_LOW = out[2]; CONT = out[3]; CONT_HIGH = out[4];
        CONT_HIGHEST = out[5]; ON_SURFACE = out[6]; ON_VARIANT = out[7]; OUTLINE = out[8]; OUTLINE_VAR = out[9];
    }

    static final int FOAM = 0xFF9CCFD8;
    static final int ROSE = 0xFFEA9A97;
    static final int GOLD = 0xFFF6C177;
    static final int LOVE = 0xFFEB6F92;

    static final int[] SEEDS = {0xFFC3A6FF, FOAM, ROSE, GOLD};

    final int primary, onPrimary, primaryContainer, onPrimaryContainer;

    Theme(int seed) {
        primary = seed;
        onPrimary = mix(seed, 0xFF000000, 0.72f);
        primaryContainer = mix(seed, SURFACE, 0.80f);
        onPrimaryContainer = mix(seed, 0xFFFFFFFF, 0.62f);
    }

    static int mix(int a, int b, float t) {
        int ar = (a >> 16) & 255, ag = (a >> 8) & 255, ab = a & 255;
        int br = (b >> 16) & 255, bg = (b >> 8) & 255, bb = b & 255;
        return 0xFF000000
                | (Math.round(ar + (br - ar) * t) << 16)
                | (Math.round(ag + (bg - ag) * t) << 8)
                | Math.round(ab + (bb - ab) * t);
    }

    static int alpha(int c, float a) {
        return (c & 0x00FFFFFF) | (Math.round(a * 255) << 24);
    }

    static Typeface weight(int w) {
        if (Build.VERSION.SDK_INT >= 28) return Typeface.create(Typeface.SANS_SERIF, w, false);
        return w >= 600 ? Typeface.DEFAULT_BOLD : Typeface.DEFAULT;
    }

    static Paint textPaint() {
        Paint p = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.SUBPIXEL_TEXT_FLAG | Paint.LINEAR_TEXT_FLAG);
        p.setFontFeatureSettings("'tnum'");
        return p;
    }

    static final long GB = 1L << 30, MB = 1L << 20;

    static String gb(long b) {
        if (b >= 100 * GB) return String.valueOf(Math.round(b / (double) GB));
        if (b >= GB) return String.format(Locale.ROOT, "%.1f", b / (double) GB);
        return String.format(Locale.ROOT, "%.2f", b / (double) GB);
    }

    static String size(long b) {
        if (b >= 1000 * GB) return String.format(Locale.ROOT, "%.1f TB", b / (double) (GB * 1024));
        if (b >= GB) return gb(b) + " GB";
        return Math.round(b / (double) MB) + " MB";
    }

    static String[] rate(double bps) {
        if (bps >= 1e9) return new String[]{String.format(Locale.ROOT, "%.1f", bps / 1e9), "GB/s"};
        if (bps >= 1e6) return new String[]{String.format(Locale.ROOT, bps >= 1e8 ? "%.0f" : "%.1f", bps / 1e6), "MB/s"};
        if (bps >= 1e3) return new String[]{String.format(Locale.ROOT, bps >= 1e5 ? "%.0f" : "%.1f", bps / 1e3), "KB/s"};
        return new String[]{String.valueOf(Math.round(bps)), "B/s"};
    }

    static String uptime(long s) {
        long d = s / 86400, h = (s % 86400) / 3600, m = (s % 3600) / 60;
        if (d > 0) return d + "d " + h + "h";
        if (h > 0) return h + "h " + m + "m";
        return m + "m";
    }
}
