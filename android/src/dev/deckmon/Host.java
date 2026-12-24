package dev.deckmon;

import android.graphics.Bitmap;

final class Host {
    static final int HISTORY = 90;

    final String name;
    String endpoint;
    boolean online, linked;
    long droppedAt;
    Snap snap;
    Media media;

    final float[] cpu = new float[HISTORY], rx = new float[HISTORY], tx = new float[HISTORY];
    private int head;
    int count;

    String artId = "", artRequested = "";
    Bitmap art;
    Cover cover;
    long artRequestedAt;

    boolean audioReady, audioStream;
    final Toggle playing = new Toggle(), shuffle = new Toggle(), loop = new Toggle(), speaker = new Toggle();

    Host(String name) {
        this.name = name;
    }

    void push(Snap s) {
        snap = s;
        cpu[head] = s.cpu;
        rx[head] = (float) s.rx;
        tx[head] = (float) s.tx;
        head = (head + 1) % HISTORY;
        if (count < HISTORY) count++;
    }

    void setMedia(Media m) {
        media = m;
        playing.actual(m != null && m.playing ? "on" : "off");
        shuffle.actual(m == null || !m.shuffleKnown ? "" : m.shuffle ? "on" : "off");
        loop.actual(m == null ? "" : m.loop);
    }

    boolean hasArt() {
        return art != null && media != null && artId.equals(media.artId);
    }

    float at(float[] a, int i) {
        return a[(head - count + i + 2 * HISTORY) % HISTORY];
    }
}
