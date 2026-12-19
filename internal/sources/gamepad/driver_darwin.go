//go:build darwin && cgo

package gamepad

// macOS backend: IOKit HID via CGO.
//
// No third-party dependency and no header install: IOKit is part of the macOS
// SDK, so the C shim below is compiled by the system toolchain. A
// CGO_ENABLED=0 macOS build has no controller support (driver_darwin_nocgo.go
// reports a permanent error), mirroring the MIDI connector's behaviour.
//
// Threading design (the part that is easy to get wrong): IOHIDManager is
// created, opened, matched and scheduled *on one C thread that owns a run
// loop*. IOKit then delivers input values on that thread. The callback does
// nothing but copy (usagePage, usage, value) into a small mutex-protected ring;
// the Go side polls and drains it. No C->Go callback, no Go calls from the
// IOKit thread, no lifetime subtleties.
//
// TODO(hardware): this backend is compile-verified (the C shim is syntax-checked
// and the Go side has unit tests for decoding) but has not been exercised on a
// real Mac yet. See the macOS section of the module README for what to check.
// macOS also only delivers HID input to the frontmost app (or a process with
// Input Monitoring permission).

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <IOKit/hid/IOHIDManager.h>
#include <IOKit/hid/IOHIDKeys.h>
#include <CoreFoundation/CoreFoundation.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <time.h>

#define GP_MAX_DEV 32
#define GP_RING   4096

typedef struct { uint32_t page; uint32_t usage; int32_t value; } gp_evt;

typedef struct {
    IOHIDManagerRef mgr;
    CFRunLoopRef    loop;
    pthread_t       thread;
    volatile int    running;
    volatile int    ready;      // 1 once the manager is open + scheduled
    int             ndev;
    char            names[GP_MAX_DEV][256];
    gp_evt          ring[GP_RING];
    int             head;
    int             tail;
    pthread_mutex_t mu;
} gp_stream;

static void gp_push(gp_stream *s, uint32_t page, uint32_t usage, int32_t value) {
    pthread_mutex_lock(&s->mu);
    int next = (s->head + 1) % GP_RING;
    if (next != s->tail) {          // full: drop instead of blocking IOKit
        s->ring[s->head].page = page;
        s->ring[s->head].usage = usage;
        s->ring[s->head].value = value;
        s->head = next;
    }
    pthread_mutex_unlock(&s->mu);
}

static void gp_value_cb(void *ctx, IOReturn res, void *sender, IOHIDValueRef value) {
    if (res != kIOReturnSuccess || value == NULL) return;
    IOHIDElementRef e = IOHIDValueGetElement(value);
    if (e == NULL) return;
    uint32_t page = IOHIDElementGetUsagePage(e);
    uint32_t usage = IOHIDElementGetUsage(e);
    if (page != kHIDPage_Button && page != kHIDPage_GenericDesktop &&
        page != kHIDPage_Simulation) return;
    gp_push((gp_stream*)ctx, page, usage, (int32_t)IOHIDValueGetIntegerValue(value));
}

static void gp_device_cb(void *ctx, IOReturn res, void *sender, IOHIDDeviceRef dev) {
    (void)res; (void)sender; (void)dev;
    // Device add/remove: refresh the name snapshot on the next poll.
    gp_stream *s = (gp_stream*)ctx;
    CFSetRef devs = IOHIDManagerCopyDevices(s->mgr);
    if (devs == NULL) return;
    pthread_mutex_lock(&s->mu);
    s->ndev = 0;
    CFIndex cnt = CFSetGetCount(devs);
    const void **vals = (const void**)malloc(sizeof(void*) * (size_t)(cnt > 0 ? cnt : 1));
    if (vals != NULL) {
        CFSetGetValues(devs, vals);
        for (CFIndex i = 0; i < cnt && s->ndev < GP_MAX_DEV; i++) {
            IOHIDDeviceRef d = (IOHIDDeviceRef)vals[i];
            CFTypeRef v = IOHIDDeviceGetProperty(d, CFSTR(kIOHIDProductKey));
            s->names[s->ndev][0] = 0;
            if (v != NULL && CFGetTypeID(v) == CFStringGetTypeID())
                CFStringGetCString((CFStringRef)v, s->names[s->ndev],
                                   sizeof(s->names[s->ndev]), kCFStringEncodingUTF8);
            s->ndev++;
        }
        free(vals);
    }
    pthread_mutex_unlock(&s->mu);
    CFRelease(devs);
}

// gp_thread owns the manager for its whole life, then runs the loop.
static void *gp_thread(void *arg) {
    gp_stream *s = (gp_stream*)arg;

    s->mgr = IOHIDManagerCreate(kCFAllocatorDefault, kIOHIDOptionsTypeNone);
    if (s->mgr == NULL) { s->ready = -1; return NULL; }

    CFMutableDictionaryRef match = CFDictionaryCreateMutable(
        kCFAllocatorDefault, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    int page = kHIDPage_GenericDesktop;
    CFNumberRef pnum = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &page);
    CFDictionarySetValue(match, CFSTR(kIOHIDDeviceUsagePageKey), pnum);
    CFRelease(pnum);
    CFMutableArrayRef usages = CFArrayCreateMutable(kCFAllocatorDefault, 3, &kCFTypeArrayCallBacks);
    int u[3] = { kHIDUsage_GD_Joystick, kHIDUsage_GD_GamePad, kHIDUsage_GD_MultiAxisController };
    for (int i = 0; i < 3; i++) {
        CFNumberRef n = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &u[i]);
        CFArrayAppendValue(usages, n);
        CFRelease(n);
    }
    CFDictionarySetValue(match, CFSTR(kIOHIDDeviceUsageKey), usages);
    CFRelease(usages);
    IOHIDManagerSetDeviceMatching(s->mgr, match);
    CFRelease(match);

    IOHIDManagerRegisterInputValueCallback(s->mgr, gp_value_cb, s);
    IOHIDManagerRegisterDeviceMatchingCallback(s->mgr, gp_device_cb, s);
    IOHIDManagerRegisterDeviceRemovalCallback(s->mgr, gp_device_cb, s);

    // Everything below runs on this thread, which is what IOKit expects.
    s->loop = CFRunLoopGetCurrent();
    CFRetain(s->loop);
    IOHIDManagerScheduleWithRunLoop(s->mgr, s->loop, kCFRunLoopDefaultMode);

    if (IOHIDManagerOpen(s->mgr, kIOHIDOptionsTypeNone) != kIOReturnSuccess) {
        s->ready = -1;
        return NULL;
    }
    gp_device_cb(s, kIOReturnSuccess, NULL, NULL); // initial snapshot
    s->ready = 1;

    while (s->running) {
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.05, true);
    }

    IOHIDManagerUnscheduleFromRunLoop(s->mgr, s->loop, kCFRunLoopDefaultMode);
    IOHIDManagerClose(s->mgr, kIOHIDOptionsTypeNone);
    CFRelease(s->mgr);
    CFRelease(s->loop);
    s->mgr = NULL;
    s->loop = NULL;
    return NULL;
}

// gp_start allocates the stream and starts its thread. Returns NULL on OOM.
static gp_stream *gp_start(void) {
    gp_stream *s = (gp_stream*)calloc(1, sizeof(gp_stream));
    if (s == NULL) return NULL;
    pthread_mutex_init(&s->mu, NULL);
    s->running = 1;
    if (pthread_create(&s->thread, NULL, gp_thread, s) != 0) {
        pthread_mutex_destroy(&s->mu);
        free(s);
        return NULL;
    }
    return s;
}

// gp_wait_ready waits until the thread finished opening (or failed).
static int gp_wait_ready(gp_stream *s, int timeout_ms) {
    for (int i = 0; i < timeout_ms / 10 && s->ready == 0; i++) {
        struct timespec ts = { 0, 10 * 1000 * 1000 };
        nanosleep(&ts, NULL);
    }
    return s->ready;
}

static void gp_stop(gp_stream *s) {
    if (s == NULL) return;
    s->running = 0;
    pthread_join(s->thread, NULL);
    pthread_mutex_destroy(&s->mu);
    free(s);
}

static int gp_ndev(gp_stream *s) {
    if (s == NULL) return 0;
    pthread_mutex_lock(&s->mu);
    int n = s->ndev;
    pthread_mutex_unlock(&s->mu);
    return n;
}

static void gp_name(gp_stream *s, int i, char *dst, size_t n) {
    dst[0] = 0;
    if (s == NULL) return;
    pthread_mutex_lock(&s->mu);
    if (i >= 0 && i < s->ndev) {
        strncpy(dst, s->names[i], n - 1);
        dst[n - 1] = 0;
    }
    pthread_mutex_unlock(&s->mu);
}

static int gp_drain(gp_stream *s, gp_evt *out, int max) {
    if (s == NULL) return 0;
    int n = 0;
    pthread_mutex_lock(&s->mu);
    while (s->tail != s->head && n < max) {
        out[n++] = s->ring[s->tail];
        s->tail = (s->tail + 1) % GP_RING;
    }
    pthread_mutex_unlock(&s->mu);
    return n;
}
*/
import "C"

import (
	"fmt"
	"log/slog"
	"sync"
	"time"
	"unsafe"

	"github.com/Qreepex/show-mapper/internal/core"
	"github.com/Qreepex/show-mapper/internal/safe"
)

func NewHW() (HW, error) { return iokitHW{}, nil }

// iokitHW shares one process-wide manager: IOKit streams every matched device
// through a single manager, so creating one per source instance would double
// delivery. Multiple show-mapper sources therefore share this stream and each
// maps the same events onto its own instance ID (documented limitation).
type iokitHW struct{}

var (
	streamOnce sync.Once
	stream     *C.gp_stream
	streamErr  error
)

func sharedStream() (*C.gp_stream, error) {
	streamOnce.Do(func() {
		stream = C.gp_start()
		if stream == nil {
			streamErr = fmt.Errorf("%w: IOKit could not allocate a HID manager", ErrUnsupported)
			return
		}
		switch C.gp_wait_ready(stream, 3000) {
		case 1:
			// ok
		case -1:
			streamErr = fmt.Errorf("%w: IOKit could not open a HID manager - allow show-mapper under System Settings > Privacy & Security > Input Monitoring", ErrUnsupported)
			C.gp_stop(stream)
			stream = nil
		default:
			streamErr = fmt.Errorf("%w: IOKit did not finish starting up (timeout)", ErrUnsupported)
		}
	})
	return stream, streamErr
}

func (iokitHW) Devices() ([]DeviceInfo, error) {
	s, err := sharedStream()
	if err != nil {
		return nil, err
	}
	n := int(C.gp_ndev(s))
	out := make([]DeviceInfo, 0, n)
	nameBuf := (*C.char)(C.malloc(256))
	if nameBuf == nil {
		return nil, fmt.Errorf("iokit: allocation failed")
	}
	defer C.free(unsafe.Pointer(nameBuf))

	controls := standardControls()
	buttons, axes := countKinds(controls)
	for i := 0; i < n; i++ {
		C.gp_name(s, C.int(i), nameBuf, 256)
		name := C.GoString(nameBuf)
		if name == "" {
			name = fmt.Sprintf("Controller %d", i+1)
		}
		out = append(out, DeviceInfo{
			Name:       name,
			Path:       fmt.Sprintf("iokit-%d", i),
			Buttons:    buttons,
			Axes:       axes,
			ControlIDs: controlIDs(controls),
		})
	}
	return out, nil
}

// iokitConn streams the shared manager's events.
type iokitConn struct {
	s        *C.gp_stream
	path     string
	name     string
	controls []core.Control
	done     chan struct{}
	closeMu  sync.Mutex
	closed   bool
}

func (c *iokitConn) Name() string             { return c.name }
func (c *iokitConn) Path() string             { return c.path }
func (c *iokitConn) Controls() []core.Control { return c.controls }

func (c *iokitConn) Close() error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.done)
	}
	return nil
}

func (iokitHW) Open(req OpenRequest, onEvent func(RawEvent)) (Conn, error) {
	s, err := sharedStream()
	if err != nil {
		return nil, err
	}
	devices, err := iokitHW{}.Devices()
	if err != nil {
		return nil, err
	}
	target, err := pickDevice(req, devices)
	if err != nil {
		return nil, err
	}

	conn := &iokitConn{
		s:        s,
		path:     target.Path,
		name:     target.Name,
		controls: standardControls(),
		done:     make(chan struct{}),
	}
	safe.Go(slog.Default(), "gamepad pump", func() { conn.pump(onEvent) })
	return conn, nil
}

// pump drains the ring and decodes usages into the connector's event model.
// All decoding lives in shared/pure code so it is unit-testable without IOKit.
func (c *iokitConn) pump(onEvent func(RawEvent)) {
	const batch = 256
	buf := (*C.gp_evt)(C.malloc(C.size_t(batch) * C.size_t(unsafe.Sizeof(C.gp_evt{}))))
	if buf == nil {
		return
	}
	defer C.free(unsafe.Pointer(buf))

	ticker := time.NewTicker(4 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
		}
		n := int(C.gp_drain(c.s, buf, batch))
		if n == 0 {
			continue
		}
		events := unsafe.Slice(buf, batch)
		now := time.Now()
		for i := 0; i < n; i++ {
			ev := events[i]
			for _, out := range decodeHID(uint32(ev.page), uint32(ev.usage), int32(ev.value)) {
				out.When = now
				onEvent(out)
			}
		}
	}
}
