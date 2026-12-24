package dev.deckmon;

final class Spring {
    float value, velocity, target;
    private boolean started;
    private final float stiffness, damping;

    Spring(float stiffness, float dampingRatio) {
        this.stiffness = stiffness;
        this.damping = 2 * dampingRatio * (float) Math.sqrt(stiffness);
    }

    void to(float t) {
        if (!started) {
            value = t;
            started = true;
        }
        target = t;
    }

    void jump(float t) {
        value = target = t;
        velocity = 0;
        started = true;
    }

    void step(float dt) {
        if (resting()) {
            value = target;
            velocity = 0;
            return;
        }
        float h = dt / 4;
        for (int i = 0; i < 4; i++) {
            velocity += (-stiffness * (value - target) - damping * velocity) * h;
            value += velocity * h;
        }
    }

    boolean resting() {
        return Math.abs(value - target) < 0.0008f && Math.abs(velocity) < 0.004f;
    }

    static float clamp(float v) {
        return v < 0 ? 0 : Math.min(v, 1);
    }
}
