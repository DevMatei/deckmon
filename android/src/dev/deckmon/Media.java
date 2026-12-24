package dev.deckmon;

import org.json.JSONObject;

final class Media {
    static final String NONE = "None", PLAYLIST = "Playlist", TRACK = "Track";

    final String player, title, artist, artId, loop;
    final boolean playing, shuffleKnown, shuffle;
    final long lengthMs;
    private final long positionMs, receivedAt;

    Media(JSONObject o, long now) {
        player = o.optString("player");
        title = o.optString("title");
        artist = o.optString("artist");
        artId = o.optString("art_id");
        loop = o.optString("loop");
        playing = o.optBoolean("playing");
        shuffleKnown = o.has("shuffle");
        shuffle = o.optBoolean("shuffle");
        lengthMs = o.optLong("length_ms");
        positionMs = o.optLong("position_ms");
        receivedAt = now;
    }

    long position(long now) {
        long p = positionMs + (playing ? now - receivedAt : 0);
        return lengthMs > 0 ? Math.min(p, lengthMs) : p;
    }
}
