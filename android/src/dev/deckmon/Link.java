package dev.deckmon;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.RejectedExecutionException;

final class Link implements Runnable {
    interface Listener {
        void onLine(Link l, String line);

        void onDown(Link l);

        boolean retryOften();
    }

    private static final int CONNECT_TIMEOUT = 2500, READ_TIMEOUT = 10_000;
    private static final long RETRY_SLOW = 60_000, RETRY_MAX = 2000;

    final String ip, key;
    final int port;
    volatile String name;
    private final Listener listener;
    private final ExecutorService writer = Executors.newSingleThreadExecutor();
    private final Object gate = new Object();
    private boolean kicked;
    private volatile boolean alive = true;
    private volatile Socket sock;

    Link(String ip, int port, String name, Listener listener) {
        this.ip = ip;
        this.port = port;
        this.name = name;
        this.key = ip + ":" + port;
        this.listener = listener;
    }

    void start() {
        new Thread(this, "link-" + key).start();
    }

    void stop() {
        alive = false;
        kick();
        Socket s = sock;
        writer.shutdown();
        if (s != null) new Thread(() -> close(s)).start();
    }

    void kick() {
        synchronized (gate) {
            kicked = true;
            gate.notifyAll();
        }
    }

    void send(String line) {
        Socket s = sock;
        if (s == null || !s.isConnected()) return;
        try {
            writer.execute(() -> {
                try {
                    s.getOutputStream().write((line + "\n").getBytes(StandardCharsets.UTF_8));
                } catch (IOException e) {
                    close(s);
                }
            });
        } catch (RejectedExecutionException ignored) {
        }
    }

    private static void close(Socket s) {
        try {
            s.close();
        } catch (IOException ignored) {
        }
    }

    private void pause(long ms) {
        long until = System.nanoTime() + ms * 1_000_000;
        synchronized (gate) {
            long left;
            while (alive && !kicked && (left = (until - System.nanoTime()) / 1_000_000) > 0) {
                try {
                    gate.wait(left);
                } catch (InterruptedException e) {
                    break;
                }
            }
            kicked = false;
        }
    }

    @Override
    public void run() {
        int failures = 0;
        while (alive) {
            boolean worked = false;
            try (Socket s = new Socket()) {
                sock = s;
                s.connect(new InetSocketAddress(ip, port), CONNECT_TIMEOUT);
                s.setSoTimeout(READ_TIMEOUT);
                s.setTcpNoDelay(true);
                s.getOutputStream().write('\n');
                BufferedReader r = new BufferedReader(new InputStreamReader(s.getInputStream(), StandardCharsets.UTF_8));
                String line;
                while (alive && (line = r.readLine()) != null) {
                    if (line.isEmpty()) continue;
                    worked = true;
                    listener.onLine(this, line);
                }
            } catch (IOException ignored) {
            } finally {
                sock = null;
            }
            if (worked) {
                failures = 0;
                listener.onDown(this);
                pause(200);
            } else {
                failures++;
                pause(listener.retryOften() ? Math.min(RETRY_MAX, 500L * failures) : RETRY_SLOW);
            }
        }
    }
}
