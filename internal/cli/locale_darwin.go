package cli

import (
	"unsafe"

	"github.com/ebitengine/purego"
)

const utf8Encoding = 0x08000100 // kCFStringEncodingUTF8

// appleLanguages is the AppleLanguages of the app with the identifier id,
// what System Settings has for it alone; of the user with "".
func appleLanguages(id string) []string {
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	var (
		stringOf  func(alloc uintptr, s string, enc uint32) uintptr
		copyValue func(key, app, user, host uintptr) uintptr
		release   func(uintptr)
		typeOf    func(uintptr) uint
		arrayType func() uint
		strType   func() uint
		count     func(uintptr) int
		at        func(uintptr, int) uintptr
		cString   func(s uintptr, buf *byte, size int, enc uint32) bool
	)
	purego.RegisterLibFunc(&stringOf, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&copyValue, cf, "CFPreferencesCopyValue")
	purego.RegisterLibFunc(&release, cf, "CFRelease")
	purego.RegisterLibFunc(&typeOf, cf, "CFGetTypeID")
	purego.RegisterLibFunc(&arrayType, cf, "CFArrayGetTypeID")
	purego.RegisterLibFunc(&strType, cf, "CFStringGetTypeID")
	purego.RegisterLibFunc(&count, cf, "CFArrayGetCount")
	purego.RegisterLibFunc(&at, cf, "CFArrayGetValueAtIndex")
	purego.RegisterLibFunc(&cString, cf, "CFStringGetCString")
	constant := func(name string) uintptr {
		p, err := purego.Dlsym(cf, name)
		if err != nil {
			return 0
		}
		return **(**uintptr)(unsafe.Pointer(&p))
	}
	app, user, host := constant("kCFPreferencesAnyApplication"), constant("kCFPreferencesCurrentUser"), constant("kCFPreferencesAnyHost")
	if app == 0 || user == 0 || host == 0 {
		return nil
	}
	if id != "" {
		app = stringOf(0, id, utf8Encoding)
		if app == 0 {
			return nil
		}
		defer release(app)
	}
	key := stringOf(0, "AppleLanguages", utf8Encoding)
	defer release(key)
	v := copyValue(key, app, user, host)
	if v == 0 {
		return nil
	}
	defer release(v)
	if typeOf(v) != arrayType() {
		return nil
	}
	var out []string
	for i := range count(v) {
		s := at(v, i)
		if s == 0 || typeOf(s) != strType() {
			continue
		}
		var buf [128]byte
		if cString(s, &buf[0], len(buf), utf8Encoding) {
			out = append(out, goString(buf[:]))
		}
	}
	return out
}

func goString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}
