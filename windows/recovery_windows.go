package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/saltosystems/winrt-go/windows/devices/bluetooth"
	"phonepage/windows/reconnect"
)

type commandOutcome int

const (
	noCommand commandOutcome = iota
	commandUnsent
	commandUnknown
)

func (outcome commandOutcome) note() string {
	switch outcome {
	case commandUnsent:
		return " 刚才的指令未发出。"
	case commandUnknown:
		return " 刚才的操作结果未知，请看手机确认。"
	default:
		return ""
	}
}

// checkLink runs on the BLE worker, including while the window is minimized.
// Require two consecutive samples to avoid reacting to a brief status change.
func (r *Remote) checkLink(worker *bleWorker) {
	link := worker.link
	if link == nil {
		return
	}
	status, err := link.device.GetConnectionStatus()
	missed := err != nil || status == bluetooth.BluetoothConnectionStatusDisconnected
	confirmed := missed && link.missedStatus
	link.missedStatus = missed
	if !confirmed {
		return
	}
	r.mu.Lock()
	if r.state.Phase != "" {
		r.mu.Unlock()
		return
	}
	r.linkLostLocked(link, "", 0, noCommand)
	r.mu.Unlock()
	worker.closeLink()
}

// The caller holds mu. The old link belongs to the worker and is closed there
// before another BLE operation can begin.
func (r *Remote) linkLostLocked(link *bleLink, action string, command byte, outcome commandOutcome) {
	if r.recovery.Active() != nil {
		return
	}
	r.state.Device = ""
	if !r.state.Settings.AutoReconnect {
		r.state.Phase = "disconnecting"
		r.setMessage("蓝牙连接已断开。请重新扫描或手动连接。"+outcome.note(), true)
		go r.finishLinkLoss()
		return
	}
	retry := r.recovery.Start()
	r.state.Phase = "reconnecting"
	r.state.ReconnectingTo = link.target.Name
	r.setMessage("蓝牙连接已断开，正在准备自动重连。"+outcome.note(), false)
	go r.recoverLink(retry, link.target, link.secret, action, command, outcome)
}

// The caller holds mu. Clearing ownership prevents an in-flight attempt from
// publishing a link or overwriting the status of a scan or disconnect.
func (r *Remote) cancelRecoveryLocked() bool {
	if !r.recovery.Cancel() {
		return false
	}
	r.state.ReconnectingTo = ""
	return true
}

func (r *Remote) recoverLink(retry *reconnect.Session, target phone, secret [16]byte, action string, command byte, outcome commandOutcome) {
	defer clear(secret[:])
	err := retry.Run(func(progress reconnect.Progress) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.recovery.Active() != retry {
			return
		}
		attempt := fmt.Sprintf("第 %d/%d 次", progress.Attempt, reconnect.MaxAttempts)
		if progress.Delay > 0 {
			r.setMessage(fmt.Sprintf("蓝牙连接已断开，%d 秒后进行%s重连。", progress.Delay/time.Second, attempt)+outcome.note(), false)
		} else {
			r.setMessage("正在进行"+attempt+"重连…"+outcome.note(), false)
		}
	}, func(ctx context.Context, number int) error {
		return r.ble.runContext(ctx, func() error {
			attemptCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			candidate := target
			var phones []phone
			if number > 1 {
				// Android may have rotated its advertising address. Try a new
				// one only when the scan has a single receiver, and authenticate
				// it using the existing key before accepting the connection.
				phones, _ = scanPhones(attemptCtx, 3*time.Second)
				if len(phones) == 1 {
					candidate = phones[0]
				}
			}
			fresh, err := openBLE(attemptCtx, candidate, secret)
			if err != nil {
				return err
			}
			var sendErr error
			replayed := number == 1 && outcome == commandUnsent
			if replayed {
				// Preserve the fast recovery path for a command that never
				// reached its write. Later attempts only restore the link.
				sendErr = fresh.send(attemptCtx, command)
				if sendErr != nil && !errors.Is(sendErr, errPhoneRejected) {
					var notSent unsentError
					if !errors.As(sendErr, &notSent) {
						outcome = commandUnknown
					}
					fresh.close()
					return sendErr
				}
			}
			r.mu.Lock()
			if !r.recovery.Complete(retry) {
				r.mu.Unlock()
				fresh.close()
				return context.Canceled
			}
			r.ble.link = fresh
			r.state.Phase, r.state.Device, r.state.ReconnectingTo = "", candidate.Name, ""
			if candidate.ID != target.ID {
				r.state.Phones = phones
			}
			r.setMessage("手机已自动重连。"+outcome.note(), outcome == commandUnknown)
			if replayed {
				r.noteSendLocked(action, command, sendErr)
				if sendErr == nil {
					r.setMessage("手机已自动重连，并接收了刚才的指令。", false)
				}
			}
			r.mu.Unlock()
			return nil
		})
	})
	if err == nil {
		return
	}
	r.mu.Lock()
	if !r.recovery.Complete(retry) {
		r.mu.Unlock()
		return
	}
	r.state.ReconnectingTo = ""
	r.state.Phase = "disconnecting"
	r.setMessage("自动重连未成功。请确认手机接收端正在运行，然后重新扫描。"+outcome.note(), true)
	r.mu.Unlock()
	r.finishLinkLoss()
}

func (r *Remote) finishLinkLoss() {
	_ = r.SetGlobal(false)
	r.mu.Lock()
	r.state.Phase = ""
	r.mu.Unlock()
}

func (r *Remote) SetAutoReconnect(on bool) error {
	r.keysMu.Lock()
	defer r.keysMu.Unlock()
	r.mu.Lock()
	next := r.state.Settings
	next.AutoReconnect = on
	if err := r.saveLocked(next); err != nil {
		r.mu.Unlock()
		return err
	}
	if on || !r.cancelRecoveryLocked() {
		r.mu.Unlock()
		return nil
	}
	r.state.Phase = "disconnecting"
	r.setMessage("已关闭并取消自动重连。可以重新扫描或连接手机。", false)
	r.mu.Unlock()
	_ = r.setGlobal(false)
	r.mu.Lock()
	r.state.Phase = ""
	r.mu.Unlock()
	return nil
}
