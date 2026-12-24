package dev.deckmon;

import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioTrack;
import android.os.SystemClock;

import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.nio.charset.StandardCharsets;

final class Speaker implements Runnable {
    private static final int RATE = 48000, FRAME = 4;
    private static final int MAX_BACKLOG = RATE * FRAME / 4;

    private final String ip;
    private final int port;
    private volatile boolean alive = true;
    private volatile Socket sock;
    final String key;

    Speaker(String ip, int port, String key) {
        this.ip = ip;
        this.port = port;
        this.key = key;
        new Thread(this, "deckmon-speaker").start();
    }

    void stop() {
        alive = false;
        Socket s = sock;
        if (s != null) new Thread(() -> {
            try {
                s.close();
            } catch (IOException ignored) {
            }
        }).start();
    }

    @Override
    public void run() {
        int min = AudioTrack.getMinBufferSize(RATE, AudioFormat.CHANNEL_OUT_STEREO, AudioFormat.ENCODING_PCM_16BIT);
        AudioTrack track = new AudioTrack.Builder()
                .setAudioAttributes(new AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_MEDIA)
                        .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build())
                .setAudioFormat(new AudioFormat.Builder()
                        .setSampleRate(RATE)
                        .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                        .setChannelMask(AudioFormat.CHANNEL_OUT_STEREO).build())
                .setBufferSizeInBytes(Math.max(min * 2, RATE * FRAME / 10))
                .setTransferMode(AudioTrack.MODE_STREAM)
                .setPerformanceMode(AudioTrack.PERFORMANCE_MODE_LOW_LATENCY)
                .build();
        byte[] buf = new byte[3840];
        while (alive) {
            try (Socket s = new Socket()) {
                sock = s;
                s.connect(new InetSocketAddress(ip, port), 3000);
                s.setTcpNoDelay(true);
                s.setSoTimeout(10_000);
                OutputStream os = s.getOutputStream();
                os.write("AUDIO\n".getBytes(StandardCharsets.US_ASCII));
                os.flush();
                InputStream in = s.getInputStream();
                track.play();
                int carry = 0;
                while (alive) {
                    int n = in.read(buf, carry, buf.length - carry);
                    if (n < 0) break;
                    n += carry;
                    int whole = n - n % FRAME;
                    int backlog = in.available();
                    if (backlog > MAX_BACKLOG) {
                        long skip = backlog - RATE * FRAME / 20;
                        skip -= skip % FRAME;
                        in.skip(skip);
                    } else if (whole > 0) {
                        track.write(buf, 0, whole);
                    }
                    carry = n - whole;
                    if (carry > 0) System.arraycopy(buf, whole, buf, 0, carry);
                }
            } catch (Exception ignored) {
            } finally {
                sock = null;
                try { track.pause(); track.flush(); } catch (Exception ignored) {}
            }
            if (alive) SystemClock.sleep(500);
        }
        track.release();
    }
}
