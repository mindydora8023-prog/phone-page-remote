package com.phonepageremote.android;

import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.Arrays;
import java.util.HashMap;
import java.util.Map;
import java.util.UUID;
import java.util.function.LongSupplier;

import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;

/** BLE authentication state. The receiver accesses it only on its main thread. */
final class PageProtocol {
    static final UUID SERVICE = UUID.fromString("0054e118-e465-4b7f-85e7-1b0963092301");
    static final UUID CHALLENGE = UUID.fromString("0054e118-e465-4b7f-85e7-1b0963092302");
    static final UUID COMMAND = UUID.fromString("0054e118-e465-4b7f-85e7-1b0963092303");
    static final UUID PAIR = UUID.fromString("0054e118-e465-4b7f-85e7-1b0963092304");
    static final UUID TELEMETRY = UUID.fromString("0054e118-e465-4b7f-85e7-1b0963092305");
    static final int KEY_LENGTH = 16;
    static final int INVALID = -1;
    static final int PING = 0;
    static final int SWIPE_LEFT = 1;
    static final int SWIPE_RIGHT = 2;
    static final int SWIPE_UP = 3;
    static final int SWIPE_DOWN = 4;
    static final int SLOW_UP = 5;
    static final int SLOW_DOWN = 6;
    static final int BACK = 7;
    static final int HOME = 8;
    static final int VOLUME_UP = 9;
    static final int VOLUME_DOWN = 10;
    static final int MEDIA_TOGGLE = 11;
    static final int REQUEST_BATTERY = 12;
    private static final int TELEMETRY_VERSION = 1;
    static final int UNKNOWN_BATTERY = 255;
    private static final int FLAG_CHARGING = 1;
    private static final int TAG_LENGTH = 16;
    private static final long VALID_MS = 15_000L;
    private static final long BATTERY_READ_MS = 2_000L;

    private final Mac mac;
    private final SecureRandom random = new SecureRandom();
    private final LongSupplier now;
    private final Map<String, Challenge> pending = new HashMap<>();
    private final Map<String, Long> batteryReadDeadline = new HashMap<>();

    PageProtocol(byte[] key, LongSupplier now) {
        this.now = now;
        try {
            mac = Mac.getInstance("HmacSHA256");
        } catch (GeneralSecurityException e) {
            throw new IllegalStateException("HmacSHA256 unavailable", e);
        }
        replaceSecret(key);
    }

    void replaceSecret(byte[] key) {
        if (key.length != KEY_LENGTH) {
            throw new IllegalArgumentException("Expected 16-byte secret");
        }
        try {
            mac.init(new SecretKeySpec(key, "HmacSHA256"));
        } catch (GeneralSecurityException e) {
            throw new IllegalStateException("HmacSHA256 key rejected", e);
        }
        clear();
    }

    byte[] issue(String address) {
        long time = now.getAsLong();
        pending.values().removeIf(challenge -> time >= challenge.expiresAt);
        batteryReadDeadline.remove(address);
        byte[] challenge = new byte[16];
        random.nextBytes(challenge);
        pending.put(address, new Challenge(challenge, time + VALID_MS));
        return challenge;
    }

    int consume(String address, byte[] value) {
        Challenge challenge = pending.remove(address);
        batteryReadDeadline.remove(address);
        long time = now.getAsLong();
        if (challenge == null || time >= challenge.expiresAt
                || value == null || value.length != 1 + TAG_LENGTH) {
            return INVALID;
        }
        int command = value[0] & 0xff;
        if (command > REQUEST_BATTERY) {
            return INVALID;
        }
        mac.update(challenge.value);
        mac.update(value[0]);
        byte[] expected = Arrays.copyOf(mac.doFinal(), TAG_LENGTH);
        if (!MessageDigest.isEqual(expected, Arrays.copyOfRange(value, 1, value.length))) {
            return INVALID;
        }
        if (command == REQUEST_BATTERY) {
            batteryReadDeadline.put(address, time + BATTERY_READ_MS);
        }
        return command;
    }

    void invalidate(String address) {
        pending.remove(address);
        batteryReadDeadline.remove(address);
    }

    // A Windows app can close while the system still holds the BLE connection.
    // Let a signed request authorize just the next battery read on that link.
    boolean takeBatteryRead(String address) {
        Long deadline = batteryReadDeadline.remove(address);
        return deadline != null && now.getAsLong() < deadline;
    }

    void clear() {
        pending.clear();
        batteryReadDeadline.clear();
    }

    // Three bytes: format version, percent (255 = unavailable), charging flags.
    static byte[] encodeTelemetry(int level, int scale, boolean charging) {
        int percent = scale > 0 && level >= 0 && level <= scale
                ? (int) (100L * level / scale) : UNKNOWN_BATTERY;
        return new byte[] { TELEMETRY_VERSION, (byte) percent, (byte) (charging ? FLAG_CHARGING : 0) };
    }

    static Telemetry decodeTelemetry(byte[] value) {
        if (value == null || value.length != 3 || value[0] != TELEMETRY_VERSION
                || (value[2] & ~FLAG_CHARGING) != 0) {
            return null;
        }
        int percent = value[1] & 0xff;
        if (percent > 100 && percent != UNKNOWN_BATTERY) {
            return null;
        }
        return new Telemetry(percent, (value[2] & FLAG_CHARGING) != 0);
    }

    static final class Telemetry {
        final int percent;
        final boolean charging;

        Telemetry(int percent, boolean charging) {
            this.percent = percent;
            this.charging = charging;
        }
    }

    private static final class Challenge {
        final byte[] value;
        final long expiresAt;

        Challenge(byte[] value, long expiresAt) {
            this.value = value;
            this.expiresAt = expiresAt;
        }
    }
}
