package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/saltosystems/winrt-go/windows/devices/bluetooth"
	gatt "github.com/saltosystems/winrt-go/windows/devices/bluetooth/genericattributeprofile"
	"github.com/saltosystems/winrt-go/windows/storage/streams"
)

const (
	requestBatteryCommand = 0x0c
	telemetryInterval     = 30 * time.Second
	telemetryMinInterval  = 3 * time.Second
	telemetryReadTimeout  = 4 * time.Second
	unknownBattery        = 255
)

type batteryTelemetry struct {
	Percent  byte `json:"percent"`
	Charging bool `json:"charging"`
}

func parseTelemetry(value []byte) (batteryTelemetry, error) {
	if len(value) != 3 || value[0] != 1 || value[2]&^byte(1) != 0 ||
		(value[1] > 100 && value[1] != unknownBattery) {
		return batteryTelemetry{}, errors.New("手机遥测格式不受支持")
	}
	return batteryTelemetry{Percent: value[1], Charging: value[2]&1 != 0}, nil
}

type signalStrength struct {
	DBm     int16  `json:"dbm"`
	Quality string `json:"quality"`
}

func classifyRSSI(dbm int16) string {
	switch {
	case dbm < -126 || dbm > 20:
		return ""
	case dbm >= -67:
		return "good"
	case dbm >= -80:
		return "fair"
	default:
		return "weak"
	}
}

func (l *bleLink) readTelemetry(ctx context.Context) (batteryTelemetry, error) {
	result, err := asyncResult[gatt.GattReadResult](ctx, time.Second)(
		l.telemetry.ReadValueWithCacheModeAsync(bluetooth.BluetoothCacheModeUncached))
	if err != nil {
		return batteryTelemetry{}, err
	}
	defer result.Release()
	if status, err := result.GetStatus(); err != nil || status != gatt.GattCommunicationStatusSuccess {
		return batteryTelemetry{}, gattStatus(status, err)
	}
	buffer, err := result.GetValue()
	if err != nil || buffer == nil {
		return batteryTelemetry{}, errors.New("手机未返回遥测数据")
	}
	defer buffer.Release()
	if size, err := buffer.GetLength(); err != nil || size != 3 {
		return batteryTelemetry{}, errors.New("手机遥测数据长度不正确")
	}
	reader, err := streams.DataReaderFromBuffer(buffer)
	if err != nil {
		return batteryTelemetry{}, err
	}
	defer reader.Release()
	value, err := reader.ReadBytes(3)
	if err != nil {
		return batteryTelemetry{}, err
	}
	return parseTelemetry(value)
}

func (l *bleLink) requestTelemetry() {
	due := l.lastTelemetry.Add(telemetryMinInterval)
	if due.Before(l.telemetryDue) {
		l.telemetryDue = due
	}
}

// Called only on the BLE worker. The UI snapshot owns immutable readings.
func (r *Remote) refreshTelemetry(link *bleLink) {
	r.mu.Lock()
	ready := r.state.Device != "" && r.state.Phase == ""
	if ready {
		dbm := int16(link.advertisedRSSI.Load() - 128)
		if quality := classifyRSSI(dbm); quality != "" {
			r.setSignalLocked(&signalStrength{DBm: dbm, Quality: quality})
		}
	}
	r.mu.Unlock()
	if !ready || link.telemetry == nil || time.Now().Before(link.telemetryDue) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), telemetryReadTimeout)
	defer cancel()
	var battery batteryTelemetry
	err := link.send(ctx, requestBatteryCommand, nil)
	if err == nil {
		battery, err = link.readTelemetry(ctx)
	}
	link.lastTelemetry = time.Now()
	link.telemetryDue = link.lastTelemetry.Add(telemetryInterval)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.Device == "" {
		return
	}
	if err != nil {
		if !link.telemetryFailed {
			r.diagnostics.add("warn", "telemetry", "读取手机电量失败")
		}
		link.telemetryFailed = true
		r.state.Battery = nil
		return
	}
	link.telemetryFailed = false
	if r.state.Battery == nil || *r.state.Battery != battery {
		r.state.Battery = &battery
		message := "手机电量不可用"
		if battery.Percent != unknownBattery {
			message = fmt.Sprintf("电量 %d%%", battery.Percent)
		}
		if battery.Charging {
			message += "，充电中"
		}
		r.diagnostics.add("info", "telemetry", message)
	}
}

// Caller holds r.mu.
func (r *Remote) setSignalLocked(signal *signalStrength) {
	previous := r.state.Signal
	if signal != nil && (previous == nil || signal.Quality != previous.Quality) {
		r.diagnostics.add("info", "telemetry", fmt.Sprintf("广播信号 %d dBm (%s)", signal.DBm, signal.Quality))
	}
	if previous == nil || signal == nil || *previous != *signal {
		r.state.Signal = signal
	}
}
