//go:build darwin

package nowplaying

/*
#cgo LDFLAGS: -framework Foundation -framework MediaPlayer

#include <objc/runtime.h>
#include <objc/message.h>
#include <CoreFoundation/CoreFoundation.h>

// Implemented in export_darwin.go via cgo //export.
extern void ynpEmitGo(char* cmd, double pos);

// kCFStringEncodingUTF8
#define YNP_UTF8 0x08000100

static id ynp_send(id o, SEL s) { return ((id(*)(id,SEL))objc_msgSend)(o,s); }
static id ynp_send1(id o, SEL s, id a) { return ((id(*)(id,SEL,id))objc_msgSend)(o,s,a); }
static id ynp_send2(id o, SEL s, id a, id b) { return ((id(*)(id,SEL,id,id))objc_msgSend)(o,s,a,b); }
static void ynp_add_target(id cmd, id target, SEL action) {
	((void(*)(id,SEL,id,SEL))objc_msgSend)(cmd, sel_registerName("addTarget:action:"), target, action);
}
static double ynp_send_d0(id o, SEL s) { return ((double(*)(id,SEL))objc_msgSend)(o,s); }
static void ynp_send_l1(id o, SEL s, long v) { ((void(*)(id,SEL,long))objc_msgSend)(o,s,v); }

static CFStringRef ynp_str(const char* s) {
	if (!s) s = "";
	return CFStringCreateWithCString(NULL, s, YNP_UTF8);
}

static void ynp_release(CFTypeRef v) { if (v) CFRelease(v); }

static void ynp_release_all(CFTypeRef* vals, int n) {
	for (int i = 0; i < n; i++) {
		if (vals[i]) CFRelease(vals[i]);
	}
}

// ---- Artwork via MPMediaItemArtwork + a capture-less global block ----

typedef struct { double w, h; } YNPSize;

static id ynp_send_size1(id o, SEL s, YNPSize sz, id b) { return ((id(*)(id,SEL,YNPSize,id))objc_msgSend)(o,s,sz,b); }

static id g_art_image = NULL;
static id g_artwork = NULL;

static id ynp_artwork_invoke(void* blk, YNPSize size) {
	(void)blk; (void)size;
	return g_art_image;
}

typedef struct YNPBlockDesc {
	unsigned long reserved, size;
	void (*copy)(void*, const void*);
	void (*dispose)(void*);
} YNPBlockDesc;

typedef struct YNPBlock {
	void* isa;
	unsigned int flags;   // int32 in Block_layout, keep the ABI offset exact
	unsigned int reserved;
	void* invoke;
	YNPBlockDesc* desc;
} YNPBlock;

static YNPBlockDesc ynp_block_desc = {0, sizeof(YNPBlock), NULL, NULL};
static YNPBlock ynp_art_block = { (void*)&_NSConcreteGlobalBlock, (1UL<<28), 0, (void*)ynp_artwork_invoke, &ynp_block_desc };

// ynp_set_artwork builds NSImage from raw image bytes and wraps it into
// MPMediaItemArtwork for the next publish.
static void ynp_set_artwork(const void* bytes, long len) {
	if (!bytes || len <= 0) return;
	CFDataRef data = CFDataCreate(NULL, (const UInt8*)bytes, (CFIndex)len);
	if (!data) return;
	id img = ynp_send1(ynp_send((id)objc_getClass("NSImage"), sel_registerName("alloc")), sel_registerName("initWithData:"), (id)data);
	CFRelease(data);
	if (!img) return;
	g_art_image = img;
	// macOS initializer: initWithBoundsSize:requestHandler: (10.13.2+);
	// initWithRequestHandler: is iOS-only and throws NSInvalidArgumentException.
	YNPSize bounds = {400, 400};
	id art = ynp_send_size1(ynp_send((id)objc_getClass("MPMediaItemArtwork"), sel_registerName("alloc")), sel_registerName("initWithBoundsSize:requestHandler:"), bounds, (id)&ynp_art_block);
	if (art) g_artwork = art;
}

// ynp_publish updates MPNowPlayingInfoCenter. Keys are the documented
// string values of MPMediaItemProperty* / MPNowPlayingInfoProperty*.
static void ynp_publish(const char* ctitle, const char* cartist, const char* calbum,
                        double duration, double elapsed, double rate, int playing) {
	CFStringRef title = ynp_str(ctitle);
	CFStringRef artist = ynp_str(cartist);
	CFStringRef album = calbum ? ynp_str(calbum) : NULL;

	CFStringRef keys[7];
	CFTypeRef vals[7];
	int n = 0;
	keys[n] = ynp_str("title");            vals[n] = CFRetain(title);   n++;
	keys[n] = ynp_str("artist");           vals[n] = CFRetain(artist);  n++;
	if (album != NULL && CFStringGetLength(album) > 0) {
		keys[n] = ynp_str("albumTitle");   vals[n] = CFRetain(album);   n++;
	}
	keys[n] = ynp_str("duration");         vals[n] = CFNumberCreate(NULL, kCFNumberDoubleType, &duration); n++;
	keys[n] = ynp_str("elapsed");          vals[n] = CFNumberCreate(NULL, kCFNumberDoubleType, &elapsed);  n++;
	keys[n] = ynp_str("rate");             vals[n] = CFNumberCreate(NULL, kCFNumberDoubleType, &rate);     n++;
	if (g_artwork) {
		keys[n] = ynp_str("artwork");      vals[n] = CFRetain((CFTypeRef)g_artwork); n++;
	}

	CFDictionaryRef d = CFDictionaryCreate(NULL, (const void**)keys, (const void**)vals, (CFIndex)n,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);

	id center = ynp_send((id)objc_getClass("MPNowPlayingInfoCenter"), sel_registerName("defaultCenter"));
	if (center) {
		ynp_send1(center, sel_registerName("setNowPlayingInfo:"), (id)d);
		ynp_send_l1(center, sel_registerName("setPlaybackState:"), playing ? 1 : 2);
	}

	ynp_release_all(vals, n);
	ynp_release_all((CFTypeRef*)keys, n);
	if (d) CFRelease(d);
	if (album) CFRelease(album);
	CFRelease(artist);
	CFRelease(title);
}

static id g_play, g_pause, g_toggle, g_next, g_prev, g_seek;

// ynp_handler is the IMP shared by all target actions. The system delivers
// commands as fresh objects (XPC), so pointer comparison against the
// registered commands never matches; each command is registered with its
// own action selector and told apart by _cmd instead.
static int ynp_handler(id self, SEL cmd, id command) {
	(void)self;
	char* what = NULL;
	double pos = 0;
	if (cmd == sel_registerName("ynpPlay:"))              what = "play";
	else if (cmd == sel_registerName("ynpPause:"))        what = "pause";
	else if (cmd == sel_registerName("ynpToggle:"))       what = "toggle";
	else if (cmd == sel_registerName("ynpNext:"))         what = "next";
	else if (cmd == sel_registerName("ynpPrev:"))         what = "previous";
	else if (cmd == sel_registerName("ynpSeek:"))         { pos = ynp_send_d0(command, sel_registerName("position")); what = "seek"; }
	else what = "unmatched";
	ynpEmitGo(what, pos);
	return 0;
}

static int ynp_target_add(id center, const char* commandSel, id* slot) {
	id cmd = ynp_send(center, sel_registerName(commandSel));
	if (!cmd) return -1;
	*slot = cmd;
	return 0;
}

static int ynp_start(void) {
	if (!objc_getClass("MPRemoteCommandCenter")) return 1;
	id center = ynp_send((id)objc_getClass("MPRemoteCommandCenter"), sel_registerName("sharedCommandCenter"));
	if (!center) return 2;

	Class tcls = objc_allocateClassPair((Class)objc_getClass("NSObject"), "YNPRemoteTarget", 0);
	if (!tcls) return 3;
	const char* actions[6] = {"ynpPlay:", "ynpPause:", "ynpToggle:", "ynpNext:", "ynpPrev:", "ynpSeek:"};
	for (int i = 0; i < 6; i++) {
		class_addMethod(tcls, sel_registerName(actions[i]), (IMP)ynp_handler, "i@:@");
	}
	objc_registerClassPair(tcls);
	id target = ynp_send((id)tcls, sel_registerName("new"));
	if (!target) return 4;

	if (ynp_target_add(center, "playCommand", &g_play) != 0)                   return 5;
	if (ynp_target_add(center, "pauseCommand", &g_pause) != 0)                  return 6;
	if (ynp_target_add(center, "togglePlayPauseCommand", &g_toggle) != 0)       return 7;
	if (ynp_target_add(center, "nextTrackCommand", &g_next) != 0)               return 8;
	if (ynp_target_add(center, "previousTrackCommand", &g_prev) != 0)           return 9;
	if (ynp_target_add(center, "changePlaybackPositionCommand", &g_seek) != 0)  return 10;

	ynp_add_target(g_play,   target, sel_registerName("ynpPlay:"));
	ynp_add_target(g_pause,  target, sel_registerName("ynpPause:"));
	ynp_add_target(g_toggle, target, sel_registerName("ynpToggle:"));
	ynp_add_target(g_next,   target, sel_registerName("ynpNext:"));
	ynp_add_target(g_prev,   target, sel_registerName("ynpPrev:"));
	ynp_add_target(g_seek,   target, sel_registerName("ynpSeek:"));
	return 0;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

func platformStart() error {
	if rc := C.ynp_start(); rc != 0 {
		return fmt.Errorf("MPRemoteCommandCenter unavailable (step %d)", int(rc))
	}
	return nil
}

func platformPublish(t Track, playing bool, position float64) {
	rate := 0.0
	if playing {
		rate = 1
	}
	ctitle := C.CString(t.Title)
	defer C.free(unsafe.Pointer(ctitle))
	cartist := C.CString(t.Artist)
	defer C.free(unsafe.Pointer(cartist))
	calbum := C.CString(t.Album)
	defer C.free(unsafe.Pointer(calbum))
	C.ynp_publish(ctitle, cartist, calbum, C.double(t.DurationSec), C.double(position), C.double(rate), cBool(playing))
}

func platformSetArtwork(data []byte) {
	if len(data) == 0 {
		return
	}
	C.ynp_set_artwork(unsafe.Pointer(&data[0]), C.long(len(data)))
}

func cBool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}
