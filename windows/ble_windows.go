package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/saltosystems/winrt-go"
	"github.com/saltosystems/winrt-go/windows/devices/bluetooth"
	"github.com/saltosystems/winrt-go/windows/devices/bluetooth/advertisement"
	gatt "github.com/saltosystems/winrt-go/windows/devices/bluetooth/genericattributeprofile"
	"github.com/saltosystems/winrt-go/windows/foundation"
	"github.com/saltosystems/winrt-go/windows/storage/streams"
)

const serviceID = "{0054E118-E465-4B7F-85E7-1B0963092301}"
const challengeID = "{0054E118-E465-4B7F-85E7-1B0963092302}"
const commandID = "{0054E118-E465-4B7F-85E7-1B0963092303}"
const pairID = "{0054E118-E465-4B7F-85E7-1B0963092304}"

const telemetryID = "{0054E118-E465-4B7F-85E7-1B0963092305}"

var errPhoneRejected = errors.New("手机拒绝了此操作")

// attGestureOff is the application ATT error ReceiverService answers with when
// its accessibility service is not running, mirroring ATT_GESTURE_OFF there.
const attGestureOff = 0x80

var errGestureOff = fmt.Errorf("%w：无障碍服务未开启", errPhoneRejected)

type phone struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Signal  *signalStrength `json:"signal,omitempty"`
	address uint64
	kind    bluetooth.BluetoothAddressType
}

type bleLink struct {
	device                      *bluetooth.BluetoothLEDevice
	session                     *gatt.GattSession
	service                     *gatt.GattDeviceService
	challenge                   *gatt.GattCharacteristic
	command                     *gatt.GattCharacteristic
	pair                        *gatt.GattCharacteristic
	target                      phone
	secret                      [16]byte
	missedStatus                bool
	telemetry                   *gatt.GattCharacteristic
	lastTelemetry, telemetryDue time.Time
	telemetryFailed             bool
	advertisedRSSI              atomic.Int32 // dBm + 128; zero means no sample.
	stopRSSI                    func()
}

// unsentError marks a failure that happened before the signed command left
// this computer, so resending it cannot swipe the phone twice.
type unsentError struct{ err error }

func (e unsentError) Error() string { return e.err.Error() }
func (e unsentError) Unwrap() error { return e.err }

type bleWorker struct {
	jobs chan func(error)
	link *bleLink
}

func newBLEWorker(checkLink func(*bleWorker)) *bleWorker {
	worker := &bleWorker{jobs: make(chan func(error))}
	go func() {
		runtime.LockOSThread()
		initErr := ole.RoInitialize(1)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case job, ok := <-worker.jobs:
				if !ok {
					return
				}
				job(initErr)
			case <-ticker.C:
				checkLink(worker)
			}
		}
	}()
	return worker
}

func (w *bleWorker) run(operation func() error) error {
	return w.runContext(context.Background(), operation)
}

func (w *bleWorker) runContext(ctx context.Context, operation func() error) error {
	result := make(chan error, 1)
	job := func(initErr error) {
		if initErr != nil {
			result <- fmt.Errorf("Windows 蓝牙初始化失败：%w", initErr)
			return
		}
		if err := ctx.Err(); err != nil {
			result <- err
			return
		}
		result <- operation()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case w.jobs <- job:
		// Once dispatched, wait for the worker to finish releasing WinRT
		// objects before the caller can reuse data captured by the job.
		return <-result
	}
}

func (w *bleWorker) closeLink() {
	if w.link != nil {
		w.link.close()
		w.link = nil
	}
}

func scanPhones(ctx context.Context, duration time.Duration) ([]phone, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var mu sync.Mutex
	found := make(map[string]phone)
	watcher, stop, err := watchAdvertisements(advertisement.BluetoothLEScanningModeActive, func(args *advertisement.BluetoothLEAdvertisementReceivedEventArgs) {
		adv, err := args.GetAdvertisement()
		if err != nil || adv == nil {
			return
		}
		defer adv.Release()
		address, err := args.GetBluetoothAddress()
		if err != nil {
			return
		}
		kind := advertisementAddressType(args)
		id := fmt.Sprintf("%012X-%d", address, kind)
		name, _ := adv.GetLocalName()
		isReceiver := advertisesService(adv)
		mu.Lock()
		defer mu.Unlock()
		item, known := found[id]
		if !known && (!isReceiver || len(found) >= 32) {
			return
		}
		if !known {
			item = phone{ID: id, address: address, kind: kind}
		}
		if name != "" {
			item.Name = name
		}
		if dbm, err := args.GetRawSignalStrengthInDBm(); err == nil {
			if quality := classifyRSSI(dbm); quality != "" {
				item.Signal = &signalStrength{DBm: dbm, Quality: quality}
			}
		}
		found[id] = item
	})
	if err != nil {
		return nil, err
	}
	defer stop()

	timer := time.NewTimer(duration)
	defer timer.Stop()
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	for waiting := true; waiting; {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			waiting = false
		case <-ticker.C:
			status, err := watcher.GetStatus()
			if err != nil {
				return nil, err
			}
			if status == advertisement.BluetoothLEAdvertisementWatcherStatusAborted {
				return nil, errors.New("蓝牙扫描被 Windows 中止，请确认适配器可用且蓝牙已打开")
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	list := make([]phone, 0, len(found))
	for _, item := range found {
		if item.Name == "" {
			item.Name = "翻页接收端"
		}
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list, nil
}

func watchAdvertisements(mode advertisement.BluetoothLEScanningMode, onReceive func(*advertisement.BluetoothLEAdvertisementReceivedEventArgs)) (*advertisement.BluetoothLEAdvertisementWatcher, func(), error) {
	watcher, err := advertisement.NewBluetoothLEAdvertisementWatcher()
	if err != nil {
		return nil, nil, err
	}
	if err := watcher.SetScanningMode(mode); err != nil {
		watcher.Release()
		return nil, nil, err
	}
	guid := winrt.ParameterizedInstanceGUID(foundation.GUIDTypedEventHandler,
		advertisement.SignatureBluetoothLEAdvertisementWatcher,
		advertisement.SignatureBluetoothLEAdvertisementReceivedEventArgs)
	received := foundation.NewTypedEventHandler(ole.NewGUID(guid), func(_ *foundation.TypedEventHandler, _, ptr unsafe.Pointer) {
		onReceive((*advertisement.BluetoothLEAdvertisementReceivedEventArgs)(ptr))
	})
	token, err := watcher.AddReceived(received)
	if err != nil {
		received.Release()
		watcher.Release()
		return nil, nil, err
	}
	stop := func() {
		_ = watcher.Stop()
		_ = watcher.RemoveReceived(token)
		received.Release()
		watcher.Release()
	}
	if err := watcher.Start(); err != nil {
		stop()
		return nil, nil, err
	}
	return watcher, stop, nil
}

func (l *bleLink) trackRSSI() {
	target := l.target
	_, stop, err := watchAdvertisements(advertisement.BluetoothLEScanningModePassive, func(args *advertisement.BluetoothLEAdvertisementReceivedEventArgs) {
		address, err := args.GetBluetoothAddress()
		if err != nil || address != target.address || advertisementAddressType(args) != target.kind {
			return
		}
		if dbm, err := args.GetRawSignalStrengthInDBm(); err == nil && classifyRSSI(dbm) != "" {
			l.advertisedRSSI.Store(int32(dbm) + 128)
		}
	})
	if err == nil {
		l.stopRSSI = stop
	}
}

func advertisementAddressType(args *advertisement.BluetoothLEAdvertisementReceivedEventArgs) bluetooth.BluetoothAddressType {
	// The binding declares the v2 interface, but omits its public getter.
	guid := ole.NewGUID(advertisement.GUIDiBluetoothLEAdvertisementReceivedEventArgs2)
	var version *ole.IInspectable
	hr, _, _ := syscall.SyscallN(args.VTable().QueryInterface,
		uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(guid)), uintptr(unsafe.Pointer(&version)))
	if hr != 0 {
		return bluetooth.BluetoothAddressTypeUnspecified
	}
	defer version.Release()
	vtable := (*struct {
		ole.IInspectableVtbl
		getAddressType uintptr
	})(unsafe.Pointer(version.RawVTable))
	var kind bluetooth.BluetoothAddressType
	hr, _, _ = syscall.SyscallN(vtable.getAddressType, uintptr(unsafe.Pointer(version)), uintptr(unsafe.Pointer(&kind)))
	if hr != 0 {
		return bluetooth.BluetoothAddressTypeUnspecified
	}
	return kind
}

func advertisesService(adv *advertisement.BluetoothLEAdvertisement) bool {
	ids, err := adv.GetServiceUuids()
	if err != nil || ids == nil {
		return false
	}
	defer ids.Release()
	size, _ := ids.GetSize()
	wanted := *ole.NewGUID(serviceID)
	for i := uint32(0); i < size; i++ {
		// IVector<GUID>.GetAt writes a GUID, rather than an interface pointer.
		var id syscall.GUID
		result, _, _ := syscall.SyscallN(ids.VTable().GetAt,
			uintptr(unsafe.Pointer(ids)), uintptr(i), uintptr(unsafe.Pointer(&id)))
		if result == 0 && ole.GUID(id) == wanted {
			return true
		}
	}
	return false
}

func openBLE(ctx context.Context, target phone, secret [16]byte) (*bleLink, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	device, err := asyncResult[bluetooth.BluetoothLEDevice](ctx, 12*time.Second)(
		bluetooth.BluetoothLEDeviceFromBluetoothAddressWithBluetoothAddressTypeAsync(target.address, target.kind))
	if err != nil {
		return nil, err
	}
	link := &bleLink{device: device, target: target, secret: secret}
	ready := false
	defer func() {
		if !ready {
			link.close()
		}
	}()
	link.keepAlive(ctx)
	if err := link.discover(ctx); err != nil {
		return nil, err
	}
	if err := link.send(ctx, 0, nil); err != nil {
		return nil, err
	}
	link.trackRSSI()
	ready = true
	return link, nil
}

// Pairing result bytes, mirroring PairRequest on the phone.
const (
	pairPending = 0
	pairAllowed = 1
	pairDenied  = 2
	pairTimeout = 3
	pairIdle    = 4
)

// errNoPairing means the phone predates the PAIR characteristic.
var errNoPairing = errors.New("PAIR_UNSUPPORTED")

// prepare connects and discovers the service without authenticating: pairing has
// to happen before any key is shared, so no challenge can be signed yet.
func prepare(ctx context.Context, target phone) (*bleLink, error) {
	device, err := asyncResult[bluetooth.BluetoothLEDevice](ctx, 12*time.Second)(
		bluetooth.BluetoothLEDeviceFromBluetoothAddressWithBluetoothAddressTypeAsync(target.address, target.kind))
	if err != nil {
		return nil, err
	}
	link := &bleLink{device: device}
	ready := false
	defer func() {
		if !ready {
			link.close()
		}
	}()
	if err := link.discover(ctx); err != nil {
		return nil, err
	}
	ready = true
	return link, nil
}

// pairPhone sends the key this computer invented and waits for the person holding
// the phone to compare the six digits and allow it.
func pairPhone(ctx context.Context, target phone, secret [16]byte) (byte, error) {
	link, err := prepare(ctx, target)
	if err != nil {
		return 0, err
	}
	defer link.close()
	if link.pair == nil {
		return 0, errNoPairing
	}
	if err := link.writePair(ctx, pairRequest(secret)); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return pairTimeout, nil
		case <-ticker.C:
		}
		result, err := link.readPair(ctx)
		if ctx.Err() != nil {
			return pairTimeout, nil
		}
		if err != nil {
			return 0, err
		}
		if result != pairPending && result != pairIdle {
			return result, nil
		}
	}
}

// pairRequest frames the key the way PairRequest.build does on the phone.
func pairRequest(secret [16]byte) []byte {
	value := make([]byte, 17)
	value[0] = 1
	copy(value[1:], secret[:])
	return value
}

func (l *bleLink) writePair(ctx context.Context, value []byte) error {
	writer, err := streams.NewDataWriter()
	if err != nil {
		return err
	}
	defer writer.Release()
	if err := writer.WriteBytes(uint32(len(value)), value); err != nil {
		return err
	}
	buffer, err := writer.DetachBuffer()
	if err != nil {
		return err
	}
	defer buffer.Release()
	if err := ctx.Err(); err != nil {
		return err
	}
	op, err := l.pair.WriteValueWithOptionAsync(buffer, gatt.GattWriteOptionWriteWithResponse)
	if err != nil {
		return err
	}
	defer op.Release()
	if err := awaitWinRT(ctx, op, 8*time.Second); err != nil {
		return err
	}
	status, err := op.GetResults()
	return gattStatus(gatt.GattCommunicationStatus(uintptr(status)), err)
}

func (l *bleLink) readPair(ctx context.Context) (byte, error) {
	result, err := asyncResult[gatt.GattReadResult](ctx, 5*time.Second)(
		l.pair.ReadValueWithCacheModeAsync(bluetooth.BluetoothCacheModeUncached))
	if err != nil {
		return 0, err
	}
	defer result.Release()
	if status, err := result.GetStatus(); err != nil || status != gatt.GattCommunicationStatusSuccess {
		return 0, gattStatus(status, err)
	}
	buffer, err := result.GetValue()
	if err != nil || buffer == nil {
		return 0, errors.New("手机未返回配对结果")
	}
	defer buffer.Release()
	reader, err := streams.DataReaderFromBuffer(buffer)
	if err != nil {
		return 0, err
	}
	defer reader.Release()
	if size, err := buffer.GetLength(); err != nil || size != 1 {
		return 0, errors.New("配对结果长度不正确")
	}
	one, err := reader.ReadBytes(1)
	if err != nil {
		return 0, err
	}
	return one[0], nil
}

func (l *bleLink) discover(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	servicesResult, err := asyncResult[gatt.GattDeviceServicesResult](ctx, 15*time.Second)(l.device.GetGattServicesWithCacheModeAsync(bluetooth.BluetoothCacheModeUncached))
	if err != nil {
		return err
	}
	defer servicesResult.Release()
	if status, err := servicesResult.GetStatus(); err != nil || status != gatt.GattCommunicationStatusSuccess {
		return gattStatus(status, err)
	}
	services, err := servicesResult.GetServices()
	if err != nil {
		return err
	}
	defer services.Release()
	count, err := services.GetSize()
	if err != nil {
		return err
	}
	wanted := syscall.GUID(*ole.NewGUID(serviceID))
	for i := uint32(0); i < count; i++ {
		ptr, err := services.GetAt(i)
		if err != nil {
			return err
		}
		item := (*gatt.GattDeviceService)(ptr)
		id, err := item.GetUuid()
		if err == nil && id == wanted {
			l.service = item
			break
		}
		item.Release()
	}
	if l.service == nil {
		return errors.New("手机上未找到翻页服务")
	}
	return l.discoverCharacteristics(ctx)
}

func (l *bleLink) discoverCharacteristics(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := asyncResult[gatt.GattCharacteristicsResult](ctx, 12*time.Second)(l.service.GetCharacteristicsWithCacheModeAsync(bluetooth.BluetoothCacheModeUncached))
	if err != nil {
		return err
	}
	defer result.Release()
	if status, err := result.GetStatus(); err != nil || status != gatt.GattCommunicationStatusSuccess {
		return gattStatus(status, err)
	}
	chars, err := result.GetCharacteristics()
	if err != nil {
		return err
	}
	defer chars.Release()
	count, err := chars.GetSize()
	if err != nil {
		return err
	}
	challenge := syscall.GUID(*ole.NewGUID(challengeID))
	command := syscall.GUID(*ole.NewGUID(commandID))
	pair := syscall.GUID(*ole.NewGUID(pairID))
	telemetry := syscall.GUID(*ole.NewGUID(telemetryID))
	for i := uint32(0); i < count; i++ {
		ptr, err := chars.GetAt(i)
		if err != nil {
			return err
		}
		item := (*gatt.GattCharacteristic)(ptr)
		id, err := item.GetUuid()
		switch {
		case err == nil && id == challenge && l.challenge == nil:
			l.challenge = item
		case err == nil && id == command && l.command == nil:
			l.command = item
		case err == nil && id == pair && l.pair == nil:
			l.pair = item
		case err == nil && id == telemetry && l.telemetry == nil:
			l.telemetry = item
		default:
			item.Release()
		}
	}
	if l.challenge == nil || l.command == nil {
		return errors.New("手机接收端版本不匹配")
	}
	return nil
}

// keepAlive asks Windows to hold the LE link open while this app uses it.
// Without a GattSession that maintains the connection, Windows drops an idle
// link after a few seconds and the next key press has to wait for, or fails
// on, a fresh connection. Failure here is not fatal: the link still works on
// demand, just less reliably.
func (l *bleLink) keepAlive(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	id, err := l.device.GetBluetoothDeviceId()
	if err != nil || id == nil {
		return
	}
	defer id.Release()
	session, err := asyncResult[gatt.GattSession](ctx, 8*time.Second)(gatt.GattSessionFromDeviceIdAsync(id))
	if err != nil {
		return
	}
	if err := session.SetMaintainConnection(true); err != nil {
		_ = session.Close()
		session.Release()
		return
	}
	l.session = session
}

func (l *bleLink) close() {
	if l.stopRSSI != nil {
		l.stopRSSI()
	}
	if l.telemetry != nil {
		l.telemetry.Release()
	}
	if l.pair != nil {
		l.pair.Release()
		l.pair = nil
	}
	if l.challenge != nil {
		l.challenge.Release()
	}
	if l.command != nil {
		l.command.Release()
	}
	if l.service != nil {
		_ = l.service.Close()
		l.service.Release()
	}
	if l.session != nil {
		_ = l.session.SetMaintainConnection(false)
		_ = l.session.Close()
		l.session.Release()
	}
	_ = l.device.Close()
	l.device.Release()
	clear(l.secret[:])
}

func (l *bleLink) send(ctx context.Context, command byte, log *diagnosticLog) error {
	if log != nil {
		log.add("info", "command", "发送 "+commandActions[command])
	}
	if err := ctx.Err(); err != nil {
		return unsent(err)
	}
	result, err := asyncResult[gatt.GattReadResult](ctx, 5*time.Second)(l.challenge.ReadValueWithCacheModeAsync(bluetooth.BluetoothCacheModeUncached))
	if err != nil {
		return unsent(notReady(err))
	}
	defer result.Release()
	if status, err := result.GetStatus(); err != nil || status != gatt.GattCommunicationStatusSuccess {
		return unsent(notReady(gattStatus(status, err)))
	}
	buffer, err := result.GetValue()
	if err != nil || buffer == nil {
		return unsent(errors.New("手机未返回验证数据"))
	}
	defer buffer.Release()
	if size, err := buffer.GetLength(); err != nil || size != 16 {
		return errors.New("手机验证数据长度不正确")
	}
	reader, err := streams.DataReaderFromBuffer(buffer)
	if err != nil {
		return err
	}
	defer reader.Release()
	challenge, err := reader.ReadBytes(16)
	if err != nil {
		return err
	}
	packet := signedCommand(l.secret, [16]byte(challenge), command)
	writer, err := streams.NewDataWriter()
	if err != nil {
		return err
	}
	defer writer.Release()
	if err := writer.WriteBytes(uint32(len(packet)), packet[:]); err != nil {
		return err
	}
	value, err := writer.DetachBuffer()
	if err != nil {
		return err
	}
	defer value.Release()
	if err := ctx.Err(); err != nil {
		return unsent(err)
	}
	started := time.Now()
	op, err := l.command.WriteValueWithOptionAsync(value, gatt.GattWriteOptionWriteWithResponse)
	if err != nil {
		return unsent(err)
	}
	defer op.Release()
	err = awaitWinRT(ctx, op, 5*time.Second)
	if err == nil {
		// The WinRT enum is written inline to the result slot, not dereferenced.
		status, resultErr := op.GetResults()
		err = gattStatus(gatt.GattCommunicationStatus(uintptr(status)), resultErr)
	}
	if err == nil {
		if command != 0 && command != requestBatteryCommand {
			l.requestTelemetry()
		}
		if log != nil {
			log.add("info", "command", "GATT 已确认 "+commandActions[command], time.Since(started))
		}
	} else if log != nil && errors.Is(err, errPhoneRejected) {
		log.add("warn", "command", "GATT 拒绝 "+commandActions[command], time.Since(started))
	}
	return err
}

// unsent wraps transport failures only: a phone that answered and said no has
// still been reached, and that answer must not be retried.
func unsent(err error) error {
	if err == nil || errors.Is(err, errPhoneRejected) {
		return err
	}
	return unsentError{err}
}

// notReady: a refused challenge read means the receiver is stopping or has
// not registered this computer yet. It says nothing about the key, so it must
// not be reported, or acted on, as a rejection.
func notReady(err error) error {
	if errors.Is(err, errPhoneRejected) {
		return errors.New("手机接收端尚未就绪")
	}
	return err
}

// winrtFailure turns a failed WinRT operation into an error. The legacy GATT
// calls report an ATT error response from the phone as an HRESULT in the
// E_BLUETOOTH_ATT_* range (0x8065xxxx), not as a ProtocolError status: the link
// is fine, the phone just said no.
func winrtFailure(hresult uint32) error {
	if hresult == 0x80650000|attGestureOff {
		return errGestureOff
	}
	if hresult&0xFFFF0000 == 0x80650000 {
		return errPhoneRejected
	}
	return fmt.Errorf("Windows 蓝牙操作已结束（0x%08X）", hresult)
}

func gattStatus(status gatt.GattCommunicationStatus, err error) error {
	if err != nil {
		return err
	}
	switch status {
	case gatt.GattCommunicationStatusSuccess:
		return nil
	case gatt.GattCommunicationStatusProtocolError, gatt.GattCommunicationStatusAccessDenied:
		return errPhoneRejected
	default:
		return fmt.Errorf("蓝牙服务不可达（%d）", status)
	}
}

func asyncResult[T any](ctx context.Context, timeout time.Duration) func(*foundation.IAsyncOperation, error) (*T, error) {
	return func(op *foundation.IAsyncOperation, err error) (*T, error) {
		if err != nil {
			return nil, err
		}
		defer op.Release()
		if err := awaitWinRT(ctx, op, timeout); err != nil {
			return nil, err
		}
		ptr, err := op.GetResults()
		if err == nil && ptr == nil {
			err = errors.New("Windows 未返回蓝牙设备或服务")
		}
		return (*T)(ptr), err
	}
}

func awaitWinRT(ctx context.Context, op *foundation.IAsyncOperation, timeout time.Duration) error {
	var info *foundation.IAsyncInfo
	guid := ole.NewGUID(foundation.GUIDIAsyncInfo)
	hresult, _, _ := syscall.SyscallN(op.VTable().QueryInterface,
		uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(guid)), uintptr(unsafe.Pointer(&info)))
	if hresult != 0 {
		return ole.NewError(hresult)
	}
	defer info.Release()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(12 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			_ = info.Cancel()
			return err
		}
		status, err := info.GetStatus()
		if err != nil {
			return err
		}
		switch status {
		case foundation.AsyncStatusCompleted:
			return nil
		case foundation.AsyncStatusError, foundation.AsyncStatusCanceled:
			hresult, err := info.GetErrorCode()
			if err != nil {
				return err
			}
			return winrtFailure(uint32(hresult.Value))
		}
		select {
		case <-ctx.Done():
			_ = info.Cancel()
			return ctx.Err()
		case <-timer.C:
			_ = info.Cancel()
			return errors.New("蓝牙响应超时")
		case <-ticker.C:
		}
	}
}
