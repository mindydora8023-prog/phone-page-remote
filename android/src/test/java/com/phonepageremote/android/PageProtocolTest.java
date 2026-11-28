package com.phonepageremote.android;

import java.security.MessageDigest;
import java.util.Arrays;
import java.util.concurrent.atomic.AtomicLong;

/** Standalone JVM coverage for the same protocol class that is bundled in the APK. */
public final class PageProtocolTest {
    private static final String WINDOWS_1 = "00:01:02:03:04:05";
    private static final String WINDOWS_2 = "00:01:02:03:04:06";
    private static int checks;

    public static void main(String[] args) throws Exception {
        byte[] key = new byte[16];
        byte[] fixedChallenge = new byte[16];
        for (int i = 0; i < 16; i++) {
            key[i] = (byte) i;
            fixedChallenge[i] = (byte) (i + 16);
        }
        // Windows pins the same signed packets, including the meaning of each new byte.
        expectPacket(key, fixedChallenge, PageProtocol.PING, "00dffb9bba4dd5a77cb537dab03e104026");
        expectPacket(key, fixedChallenge, PageProtocol.SWIPE_LEFT, "01d3e1fcf31b5ab6d1c2495680418f7832");
        expectPacket(key, fixedChallenge, PageProtocol.SWIPE_RIGHT, "029e8b06c59c92e10040579c3008e7056e");
        expectPacket(key, fixedChallenge, PageProtocol.SWIPE_DOWN, "046c66fccae9d5e70264f0e9e3cf424b49");
        expectPacket(key, fixedChallenge, PageProtocol.SWIPE_UP, "03d2b5cca4bce827e635239a0e5b89a988");
        expectPacket(key, fixedChallenge, PageProtocol.SLOW_UP, "05dc7839c1626e7cd99a2ec55dcf9582c4");
        expectPacket(key, fixedChallenge, PageProtocol.SLOW_DOWN, "06f3701650c08c98d5906c55b1c8df2c2c");
        expectPacket(key, fixedChallenge, PageProtocol.BACK, "073d2882c5d4fd26bf91ed6eb39b2ea2ad");
        expectPacket(key, fixedChallenge, PageProtocol.HOME, "081679a14b88e81bb5e57878f9aa17efdd");
        expectPacket(key, fixedChallenge, PageProtocol.VOLUME_UP, "09d4957f0591c4ac94d257d9752fb5f0bb");
        expectPacket(key, fixedChallenge, PageProtocol.VOLUME_DOWN, "0a0c0f144f8756f750c2aa6750b87a6b26");
        expectPacket(key, fixedChallenge, PageProtocol.MEDIA_TOGGLE, "0b15423ba930fe423cf1913b58e99451e8");
        expect(PageProtocol.PING == 0 && PageProtocol.SWIPE_LEFT == 1
                && PageProtocol.SWIPE_RIGHT == 2 && PageProtocol.SWIPE_DOWN == 4, "legacy command bytes");

        AtomicLong now = new AtomicLong(1L);
        PageProtocol auth = new PageProtocol(key, now::get);
        expect(!auth.isAuthenticated(WINDOWS_1), "new peer cannot read telemetry");
        for (int command = PageProtocol.PING; command <= PageProtocol.MEDIA_TOGGLE; command++) {
            byte[] challenge = auth.issue(WINDOWS_1);
            expect(challenge.length == 16, "challenge length");
            byte[] message = packet(key, challenge, command);
            expect(auth.consume(WINDOWS_1, message) == command, "authenticate command " + command);
            expect(auth.consume(WINDOWS_1, message) == PageProtocol.INVALID, "reject replay");
        }

        expect(auth.isAuthenticated(WINDOWS_1), "valid command unlocks peer telemetry");
        expect(!auth.isAuthenticated(WINDOWS_2), "authentication is per peer");
        byte[] first = auth.issue(WINDOWS_1);
        byte[] second = auth.issue(WINDOWS_1);
        expect(!Arrays.equals(first, second), "each read produces a fresh challenge");
        expect(auth.consume(WINDOWS_1, packet(key, first, 0)) == PageProtocol.INVALID, "reject superseded challenge");
        expect(auth.consume(WINDOWS_1, packet(key, second, 0)) == PageProtocol.INVALID, "failed write consumes challenge");

        byte[] a = auth.issue(WINDOWS_1);
        byte[] b = auth.issue(WINDOWS_2);
        expect(auth.consume(WINDOWS_2, packet(key, a, 1)) == PageProtocol.INVALID, "reject challenge from other peer");
        expect(auth.consume(WINDOWS_1, packet(key, a, 1)) == 1, "other peer write leaves original challenge intact");
        expect(auth.consume(WINDOWS_2, packet(key, b, 1)) == PageProtocol.INVALID, "other peer challenge consumed");

        a = auth.issue(WINDOWS_1);
        now.addAndGet(14_999L);
        expect(auth.consume(WINDOWS_1, packet(key, a, 0)) == 0, "valid before deadline");
        a = auth.issue(WINDOWS_1);
        now.addAndGet(15_000L);
        expect(auth.consume(WINDOWS_1, packet(key, a, 0)) == PageProtocol.INVALID, "expires at 15 seconds");

        a = auth.issue(WINDOWS_1);
        expect(auth.consume(WINDOWS_1, new byte[16]) == PageProtocol.INVALID, "reject short write");
        expect(auth.consume(WINDOWS_1, packet(key, a, 0)) == PageProtocol.INVALID, "short write consumes challenge");
        a = auth.issue(WINDOWS_1);
        expect(auth.consume(WINDOWS_1, new byte[18]) == PageProtocol.INVALID, "reject long write");
        a = auth.issue(WINDOWS_1);
        expect(auth.consume(WINDOWS_1, null) == PageProtocol.INVALID, "reject null write");
        a = auth.issue(WINDOWS_1);
        expect(auth.consume(WINDOWS_1, packet(key, a, 12)) == PageProtocol.INVALID, "reject unknown command with valid MAC");
        a = auth.issue(WINDOWS_1);
        expect(auth.consume(WINDOWS_1, packet(key, a, 255)) == PageProtocol.INVALID, "reject unsigned out-of-range command");
        a = auth.issue(WINDOWS_1);
        byte[] tampered = packet(key, a, 1);
        tampered[0] = PageProtocol.HOME;
        expect(auth.consume(WINDOWS_1, tampered) == PageProtocol.INVALID, "tag covers command byte");
        a = auth.issue(WINDOWS_1);
        tampered = packet(key, a, 1);
        tampered[16] ^= 1;
        expect(auth.consume(WINDOWS_1, tampered) == PageProtocol.INVALID, "reject modified tag");

        a = auth.issue(WINDOWS_1);
        b = auth.issue(WINDOWS_2);
        auth.disconnect(WINDOWS_1);
        expect(!auth.isAuthenticated(WINDOWS_1), "disconnect revokes telemetry access");
        expect(auth.consume(WINDOWS_1, packet(key, a, 0)) == PageProtocol.INVALID, "disconnect invalidates peer");
        expect(auth.consume(WINDOWS_2, packet(key, b, 0)) == 0, "disconnect preserves other peer");
        a = auth.issue(WINDOWS_1);
        b = auth.issue(WINDOWS_2);
        auth.clear();
        expect(auth.consume(WINDOWS_1, packet(key, a, 0)) == PageProtocol.INVALID, "stop invalidates first peer");
        expect(auth.consume(WINDOWS_2, packet(key, b, 0)) == PageProtocol.INVALID, "stop invalidates second peer");

        b = auth.issue(WINDOWS_2);
        expect(auth.consume(WINDOWS_2, packet(key, b, PageProtocol.PING)) == PageProtocol.PING
                && auth.isAuthenticated(WINDOWS_2), "peer authenticated before key rotation");
        byte[] replacement = key.clone();
        replacement[0] ^= 1;
        a = auth.issue(WINDOWS_1);
        auth.replaceSecret(replacement);
        expect(!auth.isAuthenticated(WINDOWS_2), "key rotation revokes telemetry access");
        expect(auth.consume(WINDOWS_1, packet(replacement, a, 0)) == PageProtocol.INVALID, "rotate clears challenges");
        a = auth.issue(WINDOWS_1);
        expect(auth.consume(WINDOWS_1, packet(key, a, 0)) == PageProtocol.INVALID, "rotate rejects old key");
        a = auth.issue(WINDOWS_1);
        expect(auth.consume(WINDOWS_1, packet(replacement, a, 0)) == 0, "rotate activates new key");
        testTelemetry();
        System.out.println("Protocol validation passed: " + checks + " assertions");
    }

    private static void testTelemetry() {
        byte[] wire = PageProtocol.encodeTelemetry(168, 200, true);
        expect(Arrays.equals(wire, new byte[] { 1, 84, 1 }), "telemetry matches Windows framing");
        expectBattery(wire, 84, true);
        expectBattery(PageProtocol.encodeTelemetry(0, 100, false), 0, false);
        expectBattery(PageProtocol.encodeTelemetry(Integer.MAX_VALUE, Integer.MAX_VALUE, false), 100, false);
        expectBattery(PageProtocol.encodeTelemetry(-1, 100, true), PageProtocol.UNKNOWN_BATTERY, true);
        expectBattery(PageProtocol.encodeTelemetry(8, 0, false), PageProtocol.UNKNOWN_BATTERY, false);
        expectBattery(PageProtocol.encodeTelemetry(101, 100, false), PageProtocol.UNKNOWN_BATTERY, false);
        for (byte[] invalid : new byte[][] { null, {}, { 1, 84 }, { 1, 84, 0, 0 }, { 2, 84, 1 },
                { 1, 101, 1 }, { 1, (byte) 254, 0 }, { 1, 84, 2 } }) {
            expect(PageProtocol.decodeTelemetry(invalid) == null, "reject malformed telemetry");
        }
    }

    private static void expectBattery(byte[] wire, int percent, boolean charging) {
        PageProtocol.Telemetry sample = PageProtocol.decodeTelemetry(wire);
        expect(sample != null && sample.percent == percent && sample.charging == charging,
                "decode battery " + percent + ", charging " + charging);
    }

    private static void expectPacket(byte[] key, byte[] challenge, int command, String expected) throws Exception {
        StringBuilder hex = new StringBuilder();
        for (byte item : packet(key, challenge, command)) {
            hex.append(String.format("%02x", item & 0xff));
        }
        expect(hex.toString().equals(expected), "independent known vector for command " + command);
    }

    private static byte[] packet(byte[] key, byte[] challenge, int command) throws Exception {
        MessageDigest sha256 = MessageDigest.getInstance("SHA-256");
        byte[] innerPad = new byte[64];
        byte[] outerPad = new byte[64];
        for (int i = 0; i < 64; i++) {
            byte k = i < key.length ? key[i] : 0;
            innerPad[i] = (byte) (k ^ 0x36);
            outerPad[i] = (byte) (k ^ 0x5c);
        }
        sha256.update(innerPad);
        sha256.update(challenge);
        sha256.update((byte) command);
        byte[] intermediate = sha256.digest();
        sha256.update(outerPad);
        byte[] hash = sha256.digest(intermediate);
        byte[] value = new byte[17];
        value[0] = (byte) command;
        System.arraycopy(hash, 0, value, 1, 16);
        return value;
    }

    private static void expect(boolean condition, String description) {
        if (!condition) {
            throw new AssertionError(description);
        }
        checks++;
    }
}
