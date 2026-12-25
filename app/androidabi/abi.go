//go:build android

// Package main 提供 NanoDesk Android 精簡 C ABI（c-shared）介面。
//
// 記憶體與執行緒模型約定：
// 1. Buffer 所有權：所有傳入指標（例如 ND_PushEncodedH264Frame 的 data）由呼叫端（Kotlin/JNI）擁有；
//    Go 端會在函式返回前同步複製或消費完畢，呼叫端可於返回後立即回收或重用該記憶體。
// 2. 回呼指標生命週期：Go 端透過 C 回呼函式指標傳出的資料指標僅在該次 callback 執行期間有效，
//    JNI/Kotlin 若需跨執行緒或非同步保留，必須在 callback 返回前自行複製。
// 3. 執行緒安全：所有匯出函式皆透過互斥鎖與原子操作保護，可由不同 JNI 執行緒安全呼叫。
// 4. 資源釋放：呼叫 ND_Stop / ND_Shutdown 會依序關閉串流中樞與引擎背景協程並釋放連線資源。
package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef void (*nd_event_cb)(const char* kind, const char* session, const char* text);
typedef void (*nd_video_cb)(const char* sid, const uint8_t* data, int len);
typedef void (*nd_control_cb)(const char* sid, const char* json_str, int len);
typedef void (*nd_keyframe_cb)(void);
typedef int  (*nd_input_cb)(int kind, int a, int b, double fx, double fy, const char* text);
typedef void (*nd_audio_cb)(const int16_t* pcm, int samples);
typedef int  (*nd_capture_cb)(int* width, int* height, uint8_t** out_buf, int* out_len);
typedef int  (*nd_clip_read_cb)(char* out_buf, int out_cap);
typedef int  (*nd_clip_write_cb)(const char* text);

static inline void call_event_cb(nd_event_cb cb, const char* kind, const char* session, const char* text) {
	if (cb) cb(kind, session, text);
}
static inline void call_video_cb(nd_video_cb cb, const char* sid, const uint8_t* data, int len) {
	if (cb) cb(sid, data, len);
}
static inline void call_control_cb(nd_control_cb cb, const char* sid, const char* json_str, int len) {
	if (cb) cb(sid, json_str, len);
}
static inline void call_keyframe_cb(nd_keyframe_cb cb) {
	if (cb) cb();
}
static inline int call_input_cb(nd_input_cb cb, int kind, int a, int b, double fx, double fy, const char* text) {
	if (!cb) return -95;
	return cb(kind, a, b, fx, fy, text);
}
static inline void call_audio_cb(nd_audio_cb cb, const int16_t* pcm, int samples) {
	if (cb) cb(pcm, samples);
}
static inline int call_capture_cb(nd_capture_cb cb, int* width, int* height, uint8_t** out_buf, int* out_len) {
	if (!cb) return -95;
	return cb(width, height, out_buf, out_len);
}
static inline int call_clip_read_cb(nd_clip_read_cb cb, char* out_buf, int out_cap) {
	if (!cb) return -95;
	return cb(out_buf, out_cap);
}
static inline int call_clip_write_cb(nd_clip_write_cb cb, const char* text) {
	if (!cb) return -95;
	return cb(text);
}
*/
import "C"

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"kvm/app/engine"
	"kvm/core/appprofile"
	"kvm/core/audio"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/clipboard"
	"kvm/core/desktop"
	"kvm/core/identity"
)

const (
	ndOK             = 0
	ndErrInvalidArg  = -22
	ndErrNotReady    = -11
	ndErrInternal    = -5
	ndErrUnsupported = -95 // 明確回報不支援，不使用假成功 Stub
)

const (
	ndStateStopped  = 0
	ndStateStarting = 1
	ndStateOnline   = 2
	ndStateOffline  = 3
)

const (
	ndInputMove   = 1
	ndInputButton = 2
	ndInputWheel  = 3
	ndInputKey    = 4
	ndInputText   = 5
	ndInputRelAll = 6
	ndInputAppCmd = 7
)

var (
	abiMu          sync.Mutex
	eng            *engine.Engine
	engStateObj    *identity.State
	hostHub        *desktop.StreamHub
	videoSink      *androidVideoSink
	hostViewPwd    string
	hostStdPwd     string
	hostAdminPwd   string
	engState       atomic.Int32
	lastErrMu      sync.Mutex
	lastErrMsg     string
	cbEvent        C.nd_event_cb
	cbVideo        C.nd_video_cb
	cbControl      C.nd_control_cb
	cbKeyframe     C.nd_keyframe_cb
	cbInput        C.nd_input_cb
	cbAudio        C.nd_audio_cb
	cbCapture      C.nd_capture_cb
	cbClipRead     C.nd_clip_read_cb
	cbClipWrite    C.nd_clip_write_cb
	captureEpoch   atomic.Uint64
	eventLoopStop  chan struct{}
	hostWidth      int
	hostHeight     int
	receiveDir     string
	audioCapCh     chan []int16
	clipSessions   = map[string]*androidClipSession{}
)

type androidClipSession struct {
	coord   *clipboard.SyncCoordinator
	allowed atomic.Bool
}

// androidVideoSink 實作 engine.VideoSink，支援 SourceEpoch 重置通知與關鍵幀恢復回饋
type androidVideoSink struct {
	mu       sync.Mutex
	sessions map[string]uint64
	feedback func(string, uint64, uint64, bool)
}

func newAndroidVideoSink() *androidVideoSink {
	return &androidVideoSink{sessions: map[string]uint64{}}
}

func (s *androidVideoSink) OpenSession(sid string) uint64 {
	s.mu.Lock()
	gen := s.sessions[sid] + 1
	s.sessions[sid] = gen
	s.mu.Unlock()
	notifyEvent("video_open", sid, fmt.Sprint(gen))
	return gen
}

func (s *androidVideoSink) Submit(ev engine.Event) bool {
	if len(ev.Data) == 0 {
		return true
	}
	notifyVideo(ev.Session, ev.Data)
	return true
}

func (s *androidVideoSink) ResetSession(sid string, gen, ep uint64) {
	notifyEvent("video_reset", sid, fmt.Sprintf("%d|%d", gen, ep))
}

func (s *androidVideoSink) CloseSession(sid string, gen uint64) {
	notifyEvent("video_close", sid, fmt.Sprint(gen))
}

func (s *androidVideoSink) Close() {}

func (s *androidVideoSink) SetFeedback(fn func(string, uint64, uint64, bool)) {
	s.mu.Lock()
	s.feedback = fn
	s.mu.Unlock()
}

func (s *androidVideoSink) report(sid string, session, epoch uint64, decoded bool) {
	s.mu.Lock()
	fn := s.feedback
	s.mu.Unlock()
	if fn != nil {
		fn(sid, session, epoch, decoded)
	}
}

func setLastError(err error) {
	lastErrMu.Lock()
	defer lastErrMu.Unlock()
	if err == nil {
		lastErrMsg = ""
	} else {
		lastErrMsg = err.Error()
	}
}

// androidInput 將遠端鍵鼠/觸控控制事件轉發至 Android 層（AccessibilityService），
// 若未註冊輸入回呼則明確回報 errors.ErrUnsupported。
type androidInput struct{}

func (a *androidInput) dispatch(kind, argA, argB int, fx, fy float64, text string) error {
	abiMu.Lock()
	cb := cbInput
	abiMu.Unlock()
	if cb == nil {
		return fmt.Errorf("android input callback not registered: %w", errors.ErrUnsupported)
	}
	var cText *C.char
	if text != "" {
		cText = C.CString(text)
		defer C.free(unsafe.Pointer(cText))
	}
	rc := int(C.call_input_cb(cb, C.int(kind), C.int(argA), C.int(argB), C.double(fx), C.double(fy), cText))
	if rc == ndErrUnsupported {
		return errors.ErrUnsupported
	}
	if rc != ndOK {
		return fmt.Errorf("android input dispatch failed: %d", rc)
	}
	return nil
}

func (a *androidInput) MoveMouseAbsolute(_, _, _, _ int, fx, fy float64) error {
	return a.dispatch(ndInputMove, 0, 0, fx, fy, "")
}

func (a *androidInput) MouseButton(button int, down bool) error {
	d := 0
	if down {
		d = 1
	}
	return a.dispatch(ndInputButton, button, d, 0, 0, "")
}

func (a *androidInput) MouseWheel(dx, dy int) error {
	return a.dispatch(ndInputWheel, dx, dy, 0, 0, "")
}

func (a *androidInput) SendKey(vk uint16, down bool) error {
	d := 0
	if down {
		d = 1
	}
	return a.dispatch(ndInputKey, int(vk), d, 0, 0, "")
}

func (a *androidInput) TypeText(text string) error {
	return a.dispatch(ndInputText, 0, 0, 0, 0, text)
}

func (a *androidInput) ReleaseAllKeys() {
	_ = a.dispatch(ndInputRelAll, 0, 0, 0, 0, "")
}

// androidCapturer 實作 capture.Capturer，僅於 MCP 呼叫 capture 時按需透過 JNI 擷取最新 IDR 單幀，
// 平時不佔用任何解碼資源。
type androidCapturer struct{}

func (c *androidCapturer) Init() error { return nil }
func (c *androidCapturer) Close() error { return nil }
func (c *androidCapturer) GetMonitors() []capture.Monitor {
	abiMu.Lock()
	w, h := hostWidth, hostHeight
	abiMu.Unlock()
	if w <= 0 || h <= 0 {
		w, h = 1080, 1920
	}
	return []capture.Monitor{{
		Index:     0,
		Device:    "android-display-0",
		Width:     w,
		Height:    h,
		IsPrimary: true,
	}}
}

func (c *androidCapturer) CaptureFrame(index int) (*capture.Frame, error) {
	if index != 0 {
		return nil, fmt.Errorf("INVALID_MONITOR")
	}
	abiMu.Lock()
	cb := cbCapture
	abiMu.Unlock()
	if cb == nil {
		return nil, fmt.Errorf("CAPTURE_UNAVAILABLE")
	}
	var cw, ch, outLen C.int
	var outBuf *C.uint8_t
	rc := C.call_capture_cb(cb, &cw, &ch, &outBuf, &outLen)
	if outBuf != nil {
		defer C.free(unsafe.Pointer(outBuf))
	}
	if rc != 0 || outBuf == nil || cw <= 0 || ch <= 0 || outLen <= 0 {
		return nil, fmt.Errorf("CAPTURE_UNAVAILABLE")
	}
	data := C.GoBytes(unsafe.Pointer(outBuf), outLen)
	return &capture.Frame{
		Width:       int(cw),
		Height:      int(ch),
		Data:        data,
		Pitch:       int(cw) * 4,
		Timestamp:   time.Now().UnixMicro(),
		SourceEpoch: captureEpoch.Load(),
	}, nil
}

func (a *androidInput) UpdateVirtualDesktopMetrics() {}

func (a *androidInput) BlockedStandardKey(vk uint16, down bool) bool { return false }

func (a *androidInput) SendAppCommand(command int) error {
	return a.dispatch(ndInputAppCmd, command, 0, 0, 0, "")
}

//export ND_Version
func ND_Version() C.int {
	return 1
}

//export ND_LastErrorCopy
func ND_LastErrorCopy(buf *C.char, cap C.int) C.int {
	if buf == nil || cap <= 0 {
		return ndErrInvalidArg
	}
	lastErrMu.Lock()
	msg := lastErrMsg
	lastErrMu.Unlock()

	maxLen := int(cap) - 1
	if len(msg) > maxLen {
		msg = msg[:maxLen]
	}
	out := unsafe.Slice((*byte)(unsafe.Pointer(buf)), int(cap))
	copy(out, msg)
	out[len(msg)] = 0
	return C.int(len(msg))
}

//export ND_RegisterCallbacks
func ND_RegisterCallbacks(onEvent C.nd_event_cb, onVideo C.nd_video_cb, onControl C.nd_control_cb, onKeyframe C.nd_keyframe_cb, onInput C.nd_input_cb, onAudio C.nd_audio_cb) {
	abiMu.Lock()
	defer abiMu.Unlock()
	cbEvent = onEvent
	cbVideo = onVideo
	cbControl = onControl
	cbKeyframe = onKeyframe
	cbInput = onInput
	cbAudio = onAudio
	if onAudio != nil {
		audio.SetPlatformPlayer(func(pcm []int16) error {
			if len(pcm) == 0 {
				return nil
			}
			abiMu.Lock()
			cb := cbAudio
			abiMu.Unlock()
			if cb == nil {
				return errors.ErrUnsupported
			}
			C.call_audio_cb(cb, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)))
			return nil
		}, func() {})
	} else {
		audio.SetPlatformPlayer(nil, nil)
	}
}

//export ND_Init
func ND_Init(serverURL *C.char, caPEM *C.char, accessKey *C.char, privKey *C.uint8_t, privKeyLen C.int) C.int {
	abiMu.Lock()
	defer abiMu.Unlock()
	if eng != nil {
		setLastError(fmt.Errorf("engine already initialized"))
		return ndErrInvalidArg
	}
	srv := ""
	if serverURL != nil {
		srv = C.GoString(serverURL)
	}
	key := ""
	if accessKey != nil {
		key = C.GoString(accessKey)
	}
	pemStr := ""
	if caPEM != nil {
		pemStr = C.GoString(caPEM)
	}
	var priv ed25519.PrivateKey
	if privKey != nil && int(privKeyLen) == ed25519.PrivateKeySize {
		priv = C.GoBytes(unsafe.Pointer(privKey), privKeyLen)
	}
	st, err := identity.NewEphemeralState(priv, identity.Settings{
		Server:           srv,
		AccessKey:        key,
		EmbeddedCA:       pemStr,
		Unattended:       hostViewPwd != "" || hostStdPwd != "" || hostAdminPwd != "",
		ViewPassword:     hostViewPwd,
		StandardPassword: hostStdPwd,
		AdminPassword:    hostAdminPwd,
		UploadGiB:        1,
	})
	if err != nil {
		setLastError(err)
		return ndErrInternal
	}
	if receiveDir != "" {
		st.Path = filepath.Join(receiveDir, "state.bin")
	}

	sink := newAndroidVideoSink()
	services := engine.Services{
		VideoSink: sink,
		ReceiveDirectory: func() (string, error) {
			abiMu.Lock()
			dir := receiveDir
			abiMu.Unlock()
			if dir == "" {
				return "", fmt.Errorf("receive directory not configured: %w", errors.ErrUnsupported)
			}
			return dir, nil
		},
		HostFactory: func(mgr *auth.AuthManager, ui desktop.HostUI) (*desktop.StreamHub, error) {
			abiMu.Lock()
			w, h := hostWidth, hostHeight
			if w <= 0 || h <= 0 {
				w, h = 1080, 1920
			}
			abiMu.Unlock()

			hub, err := desktop.NewWithDevices(mgr, ui, desktop.Devices{
				ExternalEncodedVideo: true,
				Capture:              &androidCapturer{},
				Input:                &androidInput{},
				Monitors: []capture.Monitor{{
					Index:     0,
					Device:    "android-display-0",
					Width:     w,
					Height:    h,
					IsPrimary: true,
				}},
				OnKeyframeRequest: func() {
					abiMu.Lock()
					kfCb := cbKeyframe
					abiMu.Unlock()
					C.call_keyframe_cb(kfCb)
				},
			})
			if err != nil {
				return nil, err
			}
			abiMu.Lock()
			hostHub = hub
			abiMu.Unlock()
			return hub, nil
		},
	}

	e, err := engine.NewWithServices(st, services)
	if err != nil {
		setLastError(err)
		return ndErrInternal
	}
	if receiveDir != "" {
		st.Path = filepath.Join(receiveDir, "state.bin")
	}
	eng = e
	engStateObj = st
	videoSink = sink
	engState.Store(ndStateStopped)
	setLastError(nil)
	return ndOK
}

//export ND_GetPrivateKey
func ND_GetPrivateKey(buf *C.uint8_t, cap C.int) C.int {
	if buf == nil || int(cap) < ed25519.PrivateKeySize {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	st := engStateObj
	abiMu.Unlock()
	if st == nil || len(st.Private) != ed25519.PrivateKeySize {
		return ndErrNotReady
	}
	out := unsafe.Slice((*byte)(unsafe.Pointer(buf)), ed25519.PrivateKeySize)
	copy(out, st.Private)
	return C.int(ed25519.PrivateKeySize)
}

//export ND_Start
func ND_Start() C.int {
	abiMu.Lock()
	e := eng
	if e == nil {
		abiMu.Unlock()
		setLastError(fmt.Errorf("engine not initialized"))
		return ndErrNotReady
	}
	if eventLoopStop != nil {
		abiMu.Unlock()
		return ndOK
	}
	stopCh := make(chan struct{})
	eventLoopStop = stopCh
	engState.Store(ndStateStarting)
	abiMu.Unlock()

	e.Start()
	go pumpEngineEvents(e, stopCh)
	return ndOK
}

//export ND_Reconnect
func ND_Reconnect() C.int {
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	e.Reconnect()
	return ndOK
}

func pumpEngineEvents(e *engine.Engine, stopCh <-chan struct{}) {
	for {
		select {
		case <-stopCh:
			return
		case ev, ok := <-e.Events:
			if !ok {
				return
			}
			switch ev.Kind {
			case "status":
				if ev.Text == "線上" {
					engState.Store(ndStateOnline)
				} else if len(ev.Text) > 0 {
					engState.Store(ndStateOffline)
				}
				notifyEvent(ev.Kind, ev.Session, ev.Text)
			case "control":
				notifyControl(ev.Session, ev.Data)
			default:
				notifyEvent(ev.Kind, ev.Session, ev.Text)
			}
		case fr, ok := <-e.Frames:
			if !ok {
				return
			}
			if len(fr.Data) > 0 {
				notifyVideo(fr.Session, fr.Data)
			}
		}
	}
}

func notifyEvent(kind, session, text string) {
	abiMu.Lock()
	cb := cbEvent
	abiMu.Unlock()
	if cb == nil {
		return
	}
	cKind := C.CString(kind)
	cSess := C.CString(session)
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cKind))
	defer C.free(unsafe.Pointer(cSess))
	defer C.free(unsafe.Pointer(cText))
	C.call_event_cb(cb, cKind, cSess, cText)
}

func notifyVideo(sid string, data []byte) {
	abiMu.Lock()
	cb := cbVideo
	abiMu.Unlock()
	if cb == nil || len(data) == 0 {
		return
	}
	cSid := C.CString(sid)
	defer C.free(unsafe.Pointer(cSid))
	C.call_video_cb(cb, cSid, (*C.uint8_t)(unsafe.Pointer(&data[0])), C.int(len(data)))
}

func notifyControl(sid string, data []byte) {
	abiMu.Lock()
	cb := cbControl
	abiMu.Unlock()
	if cb == nil || len(data) == 0 {
		return
	}
	cSid := C.CString(sid)
	defer C.free(unsafe.Pointer(cSid))
	cJson := C.CString(string(data))
	defer C.free(unsafe.Pointer(cJson))
	C.call_control_cb(cb, cSid, cJson, C.int(len(data)))
}

//export ND_Stop
func ND_Stop() C.int {
	abiMu.Lock()
	e := eng
	stopCh := eventLoopStop
	eventLoopStop = nil
	abiMu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if e != nil {
		e.DisconnectAll()
	}
	engState.Store(ndStateStopped)
	return ndOK
}

//export ND_Shutdown
func ND_Shutdown() C.int {
	ND_Stop()
	abiMu.Lock()
	e := eng
	eng = nil
	engStateObj = nil
	hostHub = nil
	videoSink = nil
	sessions := clipSessions
	clipSessions = map[string]*androidClipSession{}
	abiMu.Unlock()
	for _, s := range sessions {
		if s.coord != nil {
			s.coord.Close()
		}
	}
	if e != nil {
		e.Close()
	}
	return ndOK
}

//export ND_GetState
func ND_GetState() C.int {
	return C.int(engState.Load())
}

//export ND_Connect
func ND_Connect(targetID *C.char) C.int {
	if targetID == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	if err := e.Connect(C.GoString(targetID)); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_Disconnect
func ND_Disconnect(sessionID *C.char) C.int {
	if sessionID == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	e.Disconnect(C.GoString(sessionID))
	return ndOK
}

//export ND_ApproveSession
func ND_ApproveSession(sessionID *C.char, requestID *C.char, role C.int) C.int {
	if sessionID == nil || requestID == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	e.Approve(C.GoString(sessionID), C.GoString(requestID), int(role))
	return ndOK
}

//export ND_SendControl
func ND_SendControl(sessionID *C.char, jsonBytes *C.char, length C.int) C.int {
	if sessionID == nil || jsonBytes == nil || length <= 0 {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	payload := C.GoBytes(unsafe.Pointer(jsonBytes), length)
	if err := e.Command(C.GoString(sessionID), payload); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_VideoFeedback
func ND_VideoFeedback(sessionID *C.char, session C.uint64_t, epoch C.uint64_t, decoded C.int) C.int {
	if sessionID == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	sink := videoSink
	abiMu.Unlock()
	if sink == nil {
		return ndErrNotReady
	}
	sink.report(C.GoString(sessionID), uint64(session), uint64(epoch), decoded != 0)
	return ndOK
}

//export ND_SetHostResolution
func ND_SetHostResolution(width C.int, height C.int) C.int {
	if width <= 0 || height <= 0 {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	changed := (hostWidth != int(width) || hostHeight != int(height))
	hostWidth = int(width)
	hostHeight = int(height)
	abiMu.Unlock()
	if changed {
		captureEpoch.Add(1)
	}
	return ndOK
}

//export ND_RegisterCaptureCallback
func ND_RegisterCaptureCallback(cb C.nd_capture_cb) {
	abiMu.Lock()
	cbCapture = cb
	abiMu.Unlock()
}

//export ND_RegisterClipboardCallback
func ND_RegisterClipboardCallback(readCb C.nd_clip_read_cb, writeCb C.nd_clip_write_cb) {
	abiMu.Lock()
	cbClipRead = readCb
	cbClipWrite = writeCb
	abiMu.Unlock()
	if readCb != nil && writeCb != nil {
		clipboard.SetPlatformText(func() (string, error) {
			abiMu.Lock()
			fn := cbClipRead
			abiMu.Unlock()
			if fn == nil {
				return "", errors.ErrUnsupported
			}
			buf := make([]byte, 65536)
			n := int(C.call_clip_read_cb(fn, (*C.char)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
			if n == -1 {
				return "", clipboard.ErrRestricted
			}
			if n < 0 {
				return "", errors.ErrUnsupported
			}
			return string(buf[:n]), nil
		}, func(text string) error {
			abiMu.Lock()
			fn := cbClipWrite
			abiMu.Unlock()
			if fn == nil {
				return errors.ErrUnsupported
			}
			cStr := C.CString(text)
			defer C.free(unsafe.Pointer(cStr))
			rc := int(C.call_clip_write_cb(fn, cStr))
			if rc != 0 {
				return fmt.Errorf("clipboard write failed (%d)", rc)
			}
			return nil
		})
	} else {
		clipboard.SetPlatformText(nil, nil)
	}
}

//export ND_NotifyClipboardChanged
func ND_NotifyClipboardChanged() {
	clipboard.NotifyPlatformChanged()
}

//export ND_SetClipboardCapabilities
func ND_SetClipboardCapabilities(autoWatch C.int) {
	clipboard.SetPlatformCapabilities(clipboard.Capabilities{
		Text:      true,
		AutoWatch: autoWatch != 0,
	})
}

//export ND_ClipAttach
func ND_ClipAttach(sessionID *C.char, allowed C.int) C.int {
	if sessionID == nil {
		return ndErrInvalidArg
	}
	sid := C.GoString(sessionID)
	abiMu.Lock()
	e := eng
	if e == nil {
		abiMu.Unlock()
		return ndErrNotReady
	}
	if old := clipSessions[sid]; old != nil && old.coord != nil {
		old.coord.Close()
	}
	mgr := clipboard.DefaultPlatformManager()
	mgr.Start(300 * time.Millisecond)

	sess := &androidClipSession{}
	sess.allowed.Store(allowed != 0)
	sess.coord = clipboard.NewSyncCoordinator(clipboard.CoordinatorConfig{
		SessionID: sid,
		IsHost:    false,
		Manager:   mgr,
		MaxBytes:  7 * 1024 * 1024,
		Allowed:   func() bool { return sess.allowed.Load() },
		Send: func(msg any) error {
			b, err := json.Marshal(msg)
			if err != nil {
				return err
			}
			return e.Command(sid, b)
		},
		OnError: func(err error) {
			notifyEvent("clip_error", sid, err.Error())
		},
	})
	clipSessions[sid] = sess
	abiMu.Unlock()

	caps := mgr.Capabilities()
	hello, _ := json.Marshal(clipboard.ClipHello{
		Type:     clipboard.MsgClipHello,
		Protocol: clipboard.UnifiedProtocolVersion,
		Caps:     &caps,
	})
	if err := e.Command(sid, hello); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_ClipSetAuto
func ND_ClipSetAuto(sessionID *C.char, enabled C.int, allowed C.int) C.int {
	if sessionID == nil {
		return ndErrInvalidArg
	}
	sid := C.GoString(sessionID)
	abiMu.Lock()
	e := eng
	sess := clipSessions[sid]
	abiMu.Unlock()
	if e == nil || sess == nil {
		return ndErrNotReady
	}
	sess.allowed.Store(allowed != 0)
	sess.coord.SetAutoEnabled(enabled != 0)
	b, _ := json.Marshal(clipboard.ClipAuto{Type: clipboard.MsgClipAuto, Enabled: enabled != 0})
	if err := e.Command(sid, b); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_ClipManualPush
func ND_ClipManualPush(sessionID *C.char, paste C.int) C.int {
	if sessionID == nil {
		return ndErrInvalidArg
	}
	sid := C.GoString(sessionID)
	abiMu.Lock()
	sess := clipSessions[sid]
	abiMu.Unlock()
	if sess == nil || sess.coord == nil {
		return ndErrNotReady
	}
	if err := sess.coord.TriggerManualPush(paste != 0); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_ClipPull
func ND_ClipPull(sessionID *C.char) C.int {
	if sessionID == nil {
		return ndErrInvalidArg
	}
	sid := C.GoString(sessionID)
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	b, _ := json.Marshal(clipboard.ClipPull{Type: clipboard.MsgClipPull, Change: "1"})
	if err := e.Command(sid, b); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_ClipHandle
func ND_ClipHandle(sessionID *C.char, jsonBytes *C.char, length C.int) C.int {
	if sessionID == nil || jsonBytes == nil || length <= 0 {
		return ndErrInvalidArg
	}
	sid := C.GoString(sessionID)
	abiMu.Lock()
	sess := clipSessions[sid]
	abiMu.Unlock()
	if sess == nil || sess.coord == nil {
		return ndErrNotReady
	}
	var msg clipboard.ClipMessage
	if err := json.Unmarshal(C.GoBytes(unsafe.Pointer(jsonBytes), length), &msg); err != nil {
		setLastError(err)
		return ndErrInvalidArg
	}
	switch msg.Type {
	case clipboard.MsgClipReady:
		sess.coord.OnReady(msg.Version)
	case clipboard.MsgClipPush:
		sess.coord.HandlePush(msg)
	case clipboard.MsgClipAck:
		sess.coord.HandleAck(msg)
	case clipboard.MsgClipNack:
		sess.coord.HandleNack(msg)
		if msg.Message != "" {
			notifyEvent("clip_error", sid, msg.Message)
		}
	}
	return ndOK
}

//export ND_ClipDetach
func ND_ClipDetach(sessionID *C.char) {
	if sessionID == nil {
		return
	}
	sid := C.GoString(sessionID)
	abiMu.Lock()
	sess := clipSessions[sid]
	delete(clipSessions, sid)
	abiMu.Unlock()
	if sess != nil && sess.coord != nil {
		sess.coord.Close()
	}
}

//export ND_PushEncodedH264Frame
func ND_PushEncodedH264Frame(data *C.uint8_t, length C.int, isKey C.int, timestampMs C.uint32_t) C.int {
	if data == nil || length <= 0 {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	hub := hostHub
	abiMu.Unlock()
	if hub == nil {
		return ndErrNotReady
	}
	// 同步複製來自 JNI/MediaCodec 的 NAL 單元，呼叫端於函式返回後可立即釋放或重用緩衝區
	nalu := C.GoBytes(unsafe.Pointer(data), length)
	if err := hub.PushEncodedFrame(nalu, isKey != 0, uint32(timestampMs)); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_SetReceiveDir
func ND_SetReceiveDir(dir *C.char) C.int {
	if dir == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	receiveDir = C.GoString(dir)
	abiMu.Unlock()
	return ndOK
}

//export ND_SetAudioEnabled
func ND_SetAudioEnabled(sessionID *C.char, enabled C.int) C.int {
	if sessionID == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	if err := e.SetAudioEnabled(C.GoString(sessionID), enabled != 0); err != nil {
		setLastError(err)
		if errors.Is(err, errors.ErrUnsupported) {
			return ndErrUnsupported
		}
		return ndErrInternal
	}
	return ndOK
}

//export ND_SetAudioCaptureEnabled
func ND_SetAudioCaptureEnabled(enabled C.int) C.int {
	abiMu.Lock()
	if enabled != 0 {
		ch := make(chan []int16, 16)
		audioCapCh = ch
		audio.SetPlatformCapturer(func(buf []int16) (int, error) {
			pkt, ok := <-ch
			if !ok {
				return 0, errors.New("audio capturer closed")
			}
			n := copy(buf, pkt)
			return n / audio.Channels, nil
		}, func() {
			abiMu.Lock()
			if audioCapCh == ch {
				close(ch)
				audioCapCh = nil
			}
			abiMu.Unlock()
		})
	} else {
		if audioCapCh != nil {
			close(audioCapCh)
			audioCapCh = nil
		}
		audio.SetPlatformCapturer(nil, nil)
	}
	abiMu.Unlock()
	return ndOK
}

//export ND_PushAudioPCM
func ND_PushAudioPCM(pcm *C.int16_t, totalSamples C.int) C.int {
	if pcm == nil || totalSamples <= 0 {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	ch := audioCapCh
	abiMu.Unlock()
	if ch == nil {
		return ndErrNotReady
	}
	src := unsafe.Slice((*int16)(unsafe.Pointer(pcm)), int(totalSamples))
	cp := append([]int16(nil), src...)
	select {
	case ch <- cp:
		return ndOK
	default:
		// 滿載時丟棄舊包以維持低延遲
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- cp:
		default:
		}
		return ndOK
	}
}

//export ND_SendFile
func ND_SendFile(sessionID *C.char, path *C.char) C.int {
	if sessionID == nil || path == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	if err := e.SendFiles(C.GoString(sessionID), []string{C.GoString(path)}); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_CancelFiles
func ND_CancelFiles(sessionID *C.char) C.int {
	if sessionID == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	e.CancelFiles(C.GoString(sessionID))
	return ndOK
}

//export ND_StartAudioCapture
func ND_StartAudioCapture() C.int {
	setLastError(fmt.Errorf("audio capture via Go C ABI: %w", errors.ErrUnsupported))
	return ndErrUnsupported
}

//export ND_SetClipboardWatcher
func ND_SetClipboardWatcher() C.int {
	setLastError(fmt.Errorf("background clipboard watcher on Android: %w", errors.ErrUnsupported))
	return ndErrUnsupported
}

//export ND_SetHostPasswords
func ND_SetHostPasswords(viewPwd *C.char, stdPwd *C.char, adminPwd *C.char) C.int {
	vp := ""
	if viewPwd != nil {
		vp = C.GoString(viewPwd)
	}
	sp := ""
	if stdPwd != nil {
		sp = C.GoString(stdPwd)
	}
	ap := ""
	if adminPwd != nil {
		ap = C.GoString(adminPwd)
	}
	abiMu.Lock()
	hostViewPwd = vp
	hostStdPwd = sp
	hostAdminPwd = ap
	e := eng
	abiMu.Unlock()
	if e != nil {
		s := e.Settings()
		s.Unattended = (vp != "" || sp != "" || ap != "")
		s.ViewPassword = vp
		s.StandardPassword = sp
		s.AdminPassword = ap
		if err := e.SaveSettings(s); err != nil {
			setLastError(err)
			return ndErrInternal
		}
	}
	return ndOK
}

//export ND_SendChat
func ND_SendChat(sessionID *C.char, message *C.char) C.int {
	if sessionID == nil || message == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return ndErrNotReady
	}
	if err := e.SendChat(C.GoString(sessionID), C.GoString(message)); err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return ndOK
}

//export ND_GetInboundSessionsJSON
func ND_GetInboundSessionsJSON(buf *C.char, cap C.int) C.int {
	if buf == nil || cap <= 1 {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return copyCString(buf, cap, "[]")
	}
	list := e.InboundSessions()
	if list == nil {
		list = []engine.InboundSession{}
	}
	raw, err := json.Marshal(list)
	if err != nil {
		setLastError(err)
		return copyCString(buf, cap, "[]")
	}
	return copyCString(buf, cap, string(raw))
}

//export ND_GetVideoDiagnosticsJSON
func ND_GetVideoDiagnosticsJSON(sessionID *C.char, buf *C.char, cap C.int) C.int {
	if buf == nil || cap <= 1 || sessionID == nil {
		return ndErrInvalidArg
	}
	abiMu.Lock()
	e := eng
	abiMu.Unlock()
	if e == nil {
		return copyCString(buf, cap, "{}")
	}
	diag := e.VideoDiagnostics(C.GoString(sessionID))
	raw, err := json.Marshal(diag)
	if err != nil {
		setLastError(err)
		return copyCString(buf, cap, "{}")
	}
	return copyCString(buf, cap, string(raw))
}

func copyCString(buf *C.char, cap C.int, s string) C.int {
	maxLen := int(cap) - 1
	if len(s) > maxLen {
		s = s[:maxLen]
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(buf)), int(cap))
	copy(dst, s)
	dst[len(s)] = 0
	return C.int(len(s))
}

//export ND_ParseProfileJSON
func ND_ParseProfileJSON(raw *C.char, buf *C.char, cap C.int) C.int {
	if raw == nil || buf == nil || cap <= 1 {
		return ndErrInvalidArg
	}
	dec, err := appprofile.DecodeQRPayload(C.GoString(raw))
	if err != nil {
		setLastError(err)
		return ndErrInvalidArg
	}
	if dec.NeedsFetch {
		pemStr, sum, err := appprofile.FetchAndVerifyCertByFingerprint(dec.Profile.Server, dec.Fingerprint)
		if err != nil {
			setLastError(err)
			return ndErrInvalidArg
		}
		dec.Profile.CAPEM = pemStr
		dec.Summary = sum
	}
	out := map[string]any{
		"server":       dec.Profile.Server,
		"ca_pem":       dec.Profile.CAPEM,
		"access_key":   dec.Profile.AccessKey,
		"fingerprint":  appprofile.FormatFingerprint(dec.Fingerprint),
		"subject":      dec.Summary.Subject,
		"issuer":       dec.Summary.Issuer,
		"not_after":    dec.Summary.NotAfter,
		"cert_count":   dec.Summary.Count,
		"full_ca_in_qr": dec.FullCAInQR,
	}
	b, err := json.Marshal(out)
	if err != nil {
		setLastError(err)
		return ndErrInternal
	}
	if len(b) >= int(cap) {
		setLastError(fmt.Errorf("profile output buffer too small"))
		return ndErrInvalidArg
	}
	return copyCString(buf, cap, string(b))
}

//export ND_ExportProfileJSON
func ND_ExportProfileJSON(server *C.char, caPEM *C.char, accessKey *C.char, buf *C.char, cap C.int) C.int {
	if server == nil || caPEM == nil || buf == nil || cap <= 1 {
		return ndErrInvalidArg
	}
	key := ""
	if accessKey != nil {
		key = C.GoString(accessKey)
	}
	p := appprofile.Profile{
		Version:   1,
		Server:    C.GoString(server),
		CAPEM:     C.GoString(caPEM),
		AccessKey: key,
	}
	b, err := appprofile.EncodeNDProfile(p)
	if err != nil {
		setLastError(err)
		return ndErrInvalidArg
	}
	if len(b) >= int(cap) {
		setLastError(fmt.Errorf("export output buffer too small"))
		return ndErrInvalidArg
	}
	return copyCString(buf, cap, string(b))
}

//export ND_SummarizeCAPEM
func ND_SummarizeCAPEM(caPEM *C.char, buf *C.char, cap C.int) C.int {
	if caPEM == nil || buf == nil || cap <= 1 {
		return ndErrInvalidArg
	}
	sum, err := appprofile.SummarizeCA(C.GoString(caPEM))
	if err != nil {
		setLastError(err)
		return ndErrInvalidArg
	}
	out := map[string]any{
		"subject":     sum.Subject,
		"issuer":      sum.Issuer,
		"not_after":   sum.NotAfter,
		"cert_count":  sum.Count,
		"fingerprint": appprofile.FormatFingerprint(sum.SHA256),
	}
	b, err := json.Marshal(out)
	if err != nil {
		setLastError(err)
		return ndErrInternal
	}
	return copyCString(buf, cap, string(b))
}

func main() {}
