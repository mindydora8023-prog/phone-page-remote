package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCustomActionPersistence(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"mode":"custom","prev":"PageUp","next":"F10","actionA":"unknown","actionB":"back"}`), 0600); err != nil {
		t.Fatal(err)
	}
	remote := newRemote(file)
	t.Cleanup(func() { close(remote.ble.jobs) })
	state := remote.State()
	if state.Settings.Prev != "PageUp" || state.Actions != [2]string{defaultActionA, "back"} {
		t.Fatalf("loaded settings did not preserve a valid key and B mapping: %+v", state)
	}
	for _, invalid := range [][2]string{{"prev", ""}, {"next", "ping"}, {"other", "volume_up"}} {
		if err := remote.SetAction(invalid[0], invalid[1]); err == nil {
			t.Fatalf("accepted invalid mapping %v", invalid)
		}
	}
	for slot, action := range map[string]string{"prev": "media_toggle", "next": "media_toggle"} {
		if err := remote.SetAction(slot, action); err != nil {
			t.Fatal(err)
		}
	}
	if err := remote.SetMode("media"); err != nil {
		t.Fatal(err)
	}
	restored := newRemote(file)
	t.Cleanup(func() { close(restored.ble.jobs) })
	if got := restored.State().Actions; got != [2]string{"volume_down", "volume_up"} {
		t.Fatalf("media preset resolved to %v", got)
	}
	if err := restored.SetMode("custom"); err != nil {
		t.Fatal(err)
	}
	if got := restored.State().Actions; got != [2]string{"media_toggle", "media_toggle"} {
		t.Fatalf("custom actions after reload = %v", got)
	}
}

func TestActionCodesAndSignedCommands(t *testing.T) {
	var key, challenge [16]byte
	for i := range key {
		key[i], challenge[i] = byte(i), byte(i+16)
	}
	// The Android tests verify the same frames with an independent HMAC implementation.
	cases := []struct{ action, packet string }{
		{"", "00dffb9bba4dd5a77cb537dab03e104026"},
		{"swipe_left", "01d3e1fcf31b5ab6d1c2495680418f7832"},
		{"swipe_right", "029e8b06c59c92e10040579c3008e7056e"},
		{"swipe_up", "03d2b5cca4bce827e635239a0e5b89a988"},
		{"swipe_down", "046c66fccae9d5e70264f0e9e3cf424b49"},
		{"scroll_down", "05dc7839c1626e7cd99a2ec55dcf9582c4"},
		{"scroll_up", "06f3701650c08c98d5906c55b1c8df2c2c"},
		{"back", "073d2882c5d4fd26bf91ed6eb39b2ea2ad"},
		{"home", "081679a14b88e81bb5e57878f9aa17efdd"},
		{"volume_up", "09d4957f0591c4ac94d257d9752fb5f0bb"},
		{"volume_down", "0a0c0f144f8756f750c2aa6750b87a6b26"},
		{"media_toggle", "0b15423ba930fe423cf1913b58e99451e8"},
	}
	for opcode, tc := range cases {
		prefs := preferences{Mode: customMode, ActionA: tc.action, ActionB: tc.action}
		for _, slot := range []string{"prev", "next"} {
			if got := prefs.command(slot); got != byte(opcode) {
				t.Errorf("%s/%s opcode = %d, want %d", tc.action, slot, got, opcode)
			}
		}
		packet := signedCommand(key, challenge, byte(opcode))
		if got := hex.EncodeToString(packet[:]); got != tc.packet {
			t.Errorf("%s frame = %s, want %s", tc.action, got, tc.packet)
		}
	}
}

func TestTelemetryAndRSSI(t *testing.T) {
	for _, tc := range []struct {
		data []byte
		want batteryTelemetry
	}{
		{[]byte{1, 84, 1}, batteryTelemetry{84, true}},
		{[]byte{1, 0, 0}, batteryTelemetry{0, false}},
		{[]byte{1, 100, 0}, batteryTelemetry{100, false}},
		{[]byte{1, 255, 1}, batteryTelemetry{unknownBattery, true}},
	} {
		if got, err := parseTelemetry(tc.data); err != nil || got != tc.want {
			t.Errorf("parseTelemetry(%v) = %+v, %v, want %+v", tc.data, got, err, tc.want)
		}
	}
	for _, invalid := range [][]byte{nil, {1, 50}, {1, 50, 0, 0}, {2, 50, 0}, {1, 101, 0}, {1, 254, 0}, {1, 50, 2}} {
		if _, err := parseTelemetry(invalid); err == nil {
			t.Errorf("malformed telemetry accepted: %v", invalid)
		}
	}
	for dbm, quality := range map[int16]string{
		-127: "", -126: "weak", -81: "weak", -80: "fair", -68: "fair", -67: "good", -62: "good", 20: "good", 21: "", 127: "",
	} {
		if got := classifyRSSI(dbm); got != quality {
			t.Errorf("classifyRSSI(%d) = %q, want %q", dbm, got, quality)
		}
	}
}

func TestDiagnosticRingOrderingRedactionAndClear(t *testing.T) {
	var log diagnosticLog
	for i := range diagnosticCapacity + 5 {
		log.add("info", "scan", fmt.Sprintf("entry %d", i))
	}
	entries := log.snapshot()
	if len(entries) != diagnosticCapacity {
		t.Fatalf("ring holds %d entries", len(entries))
	}
	for i, entry := range entries {
		if entry.Message != fmt.Sprintf("entry %d", i+5) ||
			(i > 0 && entry.Timestamp.Before(entries[i-1].Timestamp)) {
			t.Fatalf("out of order at %d: %+v", i, entry)
		}
	}
	key := strings.Repeat("AB", 16)
	log.add("warn", "pair", "code 123456\nkey "+key+" "+strings.Repeat("电", 300), 0)
	entry := log.snapshot()[diagnosticCapacity-1]
	if strings.Contains(entry.Message, key) || strings.Contains(entry.Message, "123456") ||
		strings.Contains(entry.Message, "\n") || strings.Count(entry.Message, "[已遮盖]") != 2 ||
		utf8.RuneCountInString(entry.Message) != diagnosticMessageLimit || !strings.HasSuffix(entry.Message, "…") ||
		entry.LatencyMS == nil || *entry.LatencyMS != 0 {
		t.Fatalf("unsafe or incomplete diagnostic entry: %+v", entry)
	}
	*entry.LatencyMS = 99
	if got := *log.snapshot()[diagnosticCapacity-1].LatencyMS; got != 0 {
		t.Fatalf("changing a snapshot changed the log: %d", got)
	}
	log.clear()
	log.add("info", "scan", "after clear")
	if got := log.snapshot(); len(got) != 1 || got[0].Message != "after clear" {
		t.Fatalf("log after clear: %+v", got)
	}
}

func TestDiagnosticRingConcurrentWriters(t *testing.T) {
	var log diagnosticLog
	var writers sync.WaitGroup
	for range 4 {
		writers.Go(func() {
			for range diagnosticCapacity {
				log.add("info", "scan", "scan event")
				_ = log.snapshot()
			}
		})
	}
	writers.Wait()
	if got := len(log.snapshot()); got != diagnosticCapacity {
		t.Fatalf("concurrent log contains %d events", got)
	}
}

func TestReconnectDiagnostics(t *testing.T) {
	remote := &Remote{ble: &bleWorker{jobs: make(chan func(error))}}
	retry := remote.recovery.Start()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		remote.recoverLink(retry, phone{}, [16]byte{}, "", 0, noCommand)
	}()
	t.Cleanup(func() {
		remote.mu.Lock()
		remote.cancelRecoveryLocked()
		remote.mu.Unlock()
		<-finished
	})
	select {
	case job := <-remote.ble.jobs:
		job(errors.New("untrusted transport error: 654321"))
	case <-time.After(4 * time.Second):
		t.Fatal("reconnect did not reach the BLE worker")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(remote.Diagnostics()) >= 4 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	remote.mu.Lock()
	remote.cancelRecoveryLocked()
	remote.mu.Unlock()
	entries := remote.Diagnostics()
	want := []string{"第 1/5 次重连将在 1 秒后开始", "开始第 1/5 次重连", "第 1 次重连失败",
		"第 2/5 次重连将在 2 秒后开始", "已取消自动重连"}
	if len(entries) != len(want) {
		t.Fatalf("reconnect log = %+v", entries)
	}
	for i, entry := range entries {
		if entry.Category != "reconnect" || entry.Message != want[i] {
			t.Errorf("entry %d = %+v, want %q", i, entry, want[i])
		}
	}
}
