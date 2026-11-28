package main

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

const (
	diagnosticCapacity     = 100
	diagnosticMessageLimit = 240
)

type diagnosticEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Category  string    `json:"category"`
	Message   string    `json:"message"`
	LatencyMS *int64    `json:"latencyMs,omitempty"`
}

type diagnosticLog struct {
	mu          sync.Mutex
	entries     [diagnosticCapacity]diagnosticEntry
	next, count int
}

var (
	sensitiveDiagnosticText = regexp.MustCompile(`(?i)[0-9a-f]{32,}|\b\d{6}\b`)
	diagnosticControls      = regexp.MustCompile(`[\x00-\x1f\x7f]+`)
)

// Callers use fixed messages and safe counters. Never pass credentials, pairing
// packets, device-provided strings or raw operating system errors to this log.
func (l *diagnosticLog) add(level, category, message string, latency ...time.Duration) {
	message = sensitiveDiagnosticText.ReplaceAllString(message, "[已遮盖]")
	message = diagnosticControls.ReplaceAllString(message, " ")
	if runes := []rune(message); len(runes) > diagnosticMessageLimit {
		message = string(runes[:diagnosticMessageLimit-1]) + "…"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := diagnosticEntry{Timestamp: time.Now(), Level: level, Category: category, Message: message}
	if len(latency) > 0 {
		ms := latency[0].Milliseconds()
		entry.LatencyMS = &ms
	}
	l.entries[l.next] = entry
	l.next = (l.next + 1) % len(l.entries)
	l.count = min(l.count+1, len(l.entries))
}

func (l *diagnosticLog) snapshot() []diagnosticEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	entries := make([]diagnosticEntry, l.count)
	start := (l.next - l.count + len(l.entries)) % len(l.entries)
	for i := range entries {
		entry := l.entries[(start+i)%len(l.entries)]
		if entry.LatencyMS != nil {
			ms := *entry.LatencyMS
			entry.LatencyMS = &ms
		}
		entries[i] = entry
	}
	return entries
}

func (l *diagnosticLog) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	clear(l.entries[:])
	l.next, l.count = 0, 0
}

func (r *Remote) Diagnostics() []diagnosticEntry { return r.diagnostics.snapshot() }

func (r *Remote) ClearDiagnostics() { r.diagnostics.clear() }

func (r *Remote) CopyDiagnostics() error {
	var text strings.Builder
	fmt.Fprintf(&text, "PhonePageRemote v%s\r\n", appVersion)
	for _, entry := range r.Diagnostics() {
		fmt.Fprintf(&text, "%s [%s] [%s] %s",
			entry.Timestamp.Format(time.RFC3339Nano), entry.Level, entry.Category, entry.Message)
		if entry.LatencyMS != nil {
			fmt.Fprintf(&text, " (%d ms)", *entry.LatencyMS)
		}
		text.WriteString("\r\n")
	}
	return mygo.Clipboard.Write(transfer.TextData(text.String()))
}
