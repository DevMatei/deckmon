package dev.deckmon;

final class Toggle {
    interface Sender {
        void send(String command);
    }

    private static final long RESEND = 700, GIVE_UP = 3500;

    private String actual, wanted, command;
    private long askedAt, sentAt;

    void actual(String state) {
        actual = state;
        if (wanted != null && wanted.equals(state)) wanted = null;
    }

    String shown() {
        return wanted != null ? wanted : actual;
    }

    boolean waiting() {
        return wanted != null;
    }

    void ask(String state, String cmd, Sender out, long now) {
        wanted = state;
        command = cmd;
        askedAt = sentAt = now;
        out.send(cmd);
    }

    void tick(Sender out, long now) {
        if (wanted == null) return;
        if (now - askedAt > GIVE_UP) {
            wanted = null;
        } else if (now - sentAt > RESEND) {
            sentAt = now;
            out.send(command);
        }
    }
}
