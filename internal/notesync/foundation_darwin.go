package notesync

import (
	"bytes"
	"errors"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// What icloud_darwin.go calls of macOS: Foundation, and a few C functions.
// All of it is there from macOS 10.15 on.

var (
	selNew     = objc.RegisterName("new")
	selAlloc   = objc.RegisterName("alloc")
	selDrain   = objc.RegisterName("drain")
	selRetain  = objc.RegisterName("retain")
	selRelease = objc.RegisterName("release")
	selIsEqual = objc.RegisterName("isEqual:")

	selString  = objc.RegisterName("stringWithUTF8String:")
	selUTF8    = objc.RegisterName("UTF8String")
	selFileURL = objc.RegisterName("fileURLWithPath:isDirectory:")
	selPath    = objc.RegisterName("path")
	selCount   = objc.RegisterName("count")
	selAt      = objc.RegisterName("objectAtIndex:")
	selArray   = objc.RegisterName("arrayWithObjects:count:")
	selFor     = objc.RegisterName("objectForKey:")
	selBool    = objc.RegisterName("boolValue")
	selSince   = objc.RegisterName("timeIntervalSince1970")

	selDomain    = objc.RegisterName("domain")
	selCode      = objc.RegisterName("code")
	selUserInfo  = objc.RegisterName("userInfo")
	selDescribed = objc.RegisterName("localizedDescription")

	selManager  = objc.RegisterName("defaultManager")
	selToken    = objc.RegisterName("ubiquityIdentityToken")
	selDownload = objc.RegisterName("startDownloadingUbiquitousItemAtURL:error:")
	selValues   = objc.RegisterName("resourceValuesForKeys:error:")

	selArchive   = objc.RegisterName("archivedDataWithRootObject:requiringSecureCoding:error:")
	selUnarchive = objc.RegisterName("unarchiveTopLevelObjectWithData:error:")
	selData      = objc.RegisterName("dataWithBytes:length:")
	selBytes     = objc.RegisterName("bytes")
	selLength    = objc.RegisterName("length")

	selPresenter  = objc.RegisterName("initWithFilePresenter:")
	selCoordinate = objc.RegisterName("coordinateWritingItemAtURL:options:error:byAccessor:")
	selCancel     = objc.RegisterName("cancel")

	selUnresolved  = objc.RegisterName("unresolvedConflictVersionsOfItemAtURL:")
	selURL         = objc.RegisterName("URL")
	selModified    = objc.RegisterName("modificationDate")
	selIdentifier  = objc.RegisterName("persistentIdentifier")
	selSetResolved = objc.RegisterName("setResolved:")
	selRemove      = objc.RegisterName("removeAndReturnError:")
)

var mac struct {
	once sync.Once
	err  error

	pool, str, url, array, manager, coordinator, version, data, archiver, unarchiver objc.ID

	// keys are the NSURLResourceKeys List asks for, an NSArray for as long
	// as Gocast runs.
	keyUploaded, keyUploadError, keyConflicts, keys objc.ID
	// keyStatus is the key of a file's downloading status, status an NSArray
	// of it, and downloaded the status of one that is on the Mac while
	// iCloud has a newer one.
	keyStatus, status, downloaded objc.ID

	getPolicy func(kind, scope int32) int32
	setPolicy func(kind, scope, policy int32) int32
	renamex   uintptr // renamex_np, called for its errno
}

// setiopolicy_np's names (sys/resource.h) and renamex_np's (sys/stdio.h).
const (
	policyDownloads    = 3 // IOPOL_TYPE_VFS_MATERIALIZE_DATALESS_FILES
	policyThread       = 1 // IOPOL_SCOPE_THREAD
	policyDownloadsOff = 1 // IOPOL_MATERIALIZE_DATALESS_FILES_OFF

	renameExcl = 4 // RENAME_EXCL
)

func loadMac() error {
	mac.once.Do(func() {
		if _, mac.err = purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_NOW); mac.err != nil {
			return
		}
		for name, c := range map[string]*objc.ID{
			"NSAutoreleasePool": &mac.pool, "NSString": &mac.str, "NSURL": &mac.url, "NSArray": &mac.array,
			"NSFileManager": &mac.manager, "NSFileCoordinator": &mac.coordinator, "NSFileVersion": &mac.version,
			"NSData": &mac.data, "NSKeyedArchiver": &mac.archiver, "NSKeyedUnarchiver": &mac.unarchiver,
		} {
			if *c = objc.ID(objc.GetClass(name)); *c == 0 {
				mac.err = errors.New("no class " + name)
				return
			}
		}
		for name, k := range map[string]*objc.ID{
			"NSURLUbiquitousItemIsUploadedKey": &mac.keyUploaded, "NSURLUbiquitousItemUploadingErrorKey": &mac.keyUploadError,
			"NSURLUbiquitousItemHasUnresolvedConflictsKey": &mac.keyConflicts,
			"NSURLUbiquitousItemDownloadingStatusKey":      &mac.keyStatus, "NSURLUbiquitousItemDownloadingStatusDownloaded": &mac.downloaded,
		} {
			p, err := purego.Dlsym(purego.RTLD_DEFAULT, name)
			if err != nil {
				mac.err = err
				return
			}
			*k = *(*objc.ID)(at(p))
		}
		if mac.renamex, mac.err = purego.Dlsym(purego.RTLD_DEFAULT, "renamex_np"); mac.err != nil {
			return
		}
		purego.RegisterLibFunc(&mac.getPolicy, purego.RTLD_DEFAULT, "getiopolicy_np")
		purego.RegisterLibFunc(&mac.setPolicy, purego.RTLD_DEFAULT, "setiopolicy_np")

		keys := []objc.ID{mac.keyUploaded, mac.keyUploadError, mac.keyConflicts}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pool := mac.pool.Send(selNew)
		mac.keys = mac.array.Send(selArray, &keys[0], uint(len(keys))).Send(selRetain)
		mac.status = mac.array.Send(selArray, &mac.keyStatus, uint(1)).Send(selRetain)
		pool.Send(selDrain)
	})
	return mac.err
}

// at is the pointer to the address p, which C gave.
func at(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// onThread runs fn on a thread that is its own for as long: with an
// autorelease pool, for Objective-C, and so that reading a file that is only
// in iCloud fails (EDEADLK) instead of downloading it. Both are the
// thread's. The blocks fn gives a file coordinator run on it too.
func onThread(fn func() error) error {
	if err := loadMac(); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if was := mac.getPolicy(policyDownloads, policyThread); was >= 0 {
		mac.setPolicy(policyDownloads, policyThread, policyDownloadsOff)
		defer mac.setPolicy(policyDownloads, policyThread, was)
	}
	pool := mac.pool.Send(selNew)
	defer pool.Send(selDrain)
	return fn()
}

// The following are for fn of onThread: what they give is autoreleased.

func nsString(s string) objc.ID { return mac.str.Send(selString, s) }

// goString is the text of an NSString, "" for nil.
func goString(s objc.ID) string {
	if s == 0 {
		return ""
	}
	return objc.Send[string](s, selUTF8)
}

// fileURL is a new NSURL of the file at path: one that is new has no
// resource values cached.
func fileURL(path string) objc.ID {
	return mac.url.Send(selFileURL, nsString(path), false)
}

// each calls fn with each object of an NSArray, none for nil.
func each(array objc.ID, fn func(objc.ID)) {
	if array == 0 {
		return
	}
	for i := range objc.Send[uint](array, selCount) {
		fn(array.Send(selAt, i))
	}
}

// archived is obj as data, nil when it can't be; unarchived the other way.
func archived(obj objc.ID) []byte {
	if obj == 0 {
		return nil
	}
	data := mac.archiver.Send(selArchive, obj, false, uintptr(0))
	if data == 0 {
		return nil
	}
	n := objc.Send[uint](data, selLength)
	if n == 0 {
		return nil
	}
	return bytes.Clone(unsafe.Slice(objc.Send[*byte](data, selBytes), n))
}

func unarchived(data []byte) objc.ID {
	if len(data) == 0 {
		return 0
	}
	d := mac.data.Send(selData, &data[0], uint(len(data)))
	return mac.unarchiver.Send(selUnarchive, d, uintptr(0))
}

// goTime is an NSDate's time, zero for nil.
func goTime(date objc.ID) time.Time {
	if date == 0 {
		return time.Time{}
	}
	s, frac := math.Modf(objc.Send[float64](date, selSince))
	return time.Unix(int64(s), int64(frac*1e9))
}

// The errors of Foundation and FileProvider that mean something here.
const (
	cocoaDomain        = "NSCocoaErrorDomain"
	cocoaNoRead        = 257  // NSFileReadNoPermissionError
	cocoaNoWrite       = 513  // NSFileWriteNoPermissionError
	cocoaCancelled     = 3072 // NSUserCancelledError
	cocoaQuota         = 4354 // NSUbiquitousFileNotUploadedDueToQuotaError
	cocoaServer        = 4355 // NSUbiquitousFileUbiquityServerNotAvailable
	posixDomain        = "NSPOSIXErrorDomain"
	fileProviderDomain = "NSFileProviderErrorDomain"
	providerQuota      = -1003 // NSFileProviderErrorInsufficientQuota
	providerServer     = -1004 // NSFileProviderErrorServerUnreachable
)

// nsError is an NSError's text and what it is, here or below.
type nsError struct {
	text  string
	codes []nsCode // its own, and those of the errors under it
}

type nsCode struct {
	domain string
	code   int
}

func (e *nsError) Error() string { return e.text }

func (e *nsError) is(domain string, codes ...int) bool {
	for _, c := range e.codes {
		for _, code := range codes {
			if c.domain == domain && c.code == code {
				return true
			}
		}
	}
	return false
}

// Is makes it match the errno it stands for (syscall.EPERM and such).
func (e *nsError) Is(target error) bool {
	if errno, ok := target.(syscall.Errno); ok {
		return e.is(posixDomain, int(errno))
	}
	return false
}

// goError is an NSError in Go, nil for nil.
func goError(err objc.ID) *nsError {
	if err == 0 {
		return nil
	}
	e := &nsError{text: goString(err.Send(selDescribed))}
	// An error under an error, and so on; not without an end.
	for range 5 {
		e.codes = append(e.codes, nsCode{goString(err.Send(selDomain)), objc.Send[int](err, selCode)})
		info := err.Send(selUserInfo)
		if info == 0 {
			break
		}
		if err = info.Send(selFor, nsString("NSUnderlyingError")); err == 0 {
			break
		}
	}
	return e
}

// renameNew renames from to to unless there is a file to: EEXIST then.
func renameNew(from, to string) error {
	f, err := syscall.BytePtrFromString(from)
	if err != nil {
		return err
	}
	t, err := syscall.BytePtrFromString(to)
	if err != nil {
		return err
	}
	r, _, errno := purego.SyscallN(mac.renamex, uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(t)), renameExcl)
	runtime.KeepAlive(f)
	runtime.KeepAlive(t)
	if int32(r) != 0 {
		return syscall.Errno(uint32(errno)) // an int, in a wider register
	}
	return nil
}

// reachable reports whether the Mac has a network that leads out, which the
// system knows without sending anything (SCNetworkReachability of 0.0.0.0,
// the way to the internet, by IPv6 too).
var reachable = sync.OnceValue(func() func() bool {
	never := func() bool { return false }
	sc, err := purego.Dlopen("/System/Library/Frameworks/SystemConfiguration.framework/SystemConfiguration", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return never
	}
	var create func(alloc uintptr, address *[16]byte) uintptr
	var flagsOf func(target uintptr, flags *uint32) bool
	purego.RegisterLibFunc(&create, sc, "SCNetworkReachabilityCreateWithAddress")
	purego.RegisterLibFunc(&flagsOf, sc, "SCNetworkReachabilityGetFlags")
	// A sockaddr_in: its length, AF_INET, and the rest 0. The target is
	// kept for as long as Gocast runs.
	target := create(0, &[16]byte{16, syscall.AF_INET})
	if target == 0 {
		return never
	}
	const reachable, connectionRequired = 1 << 1, 1 << 2 // kSCNetworkReachabilityFlags…
	return func() bool {
		var flags uint32
		return flagsOf(target, &flags) && flags&reachable != 0 && flags&connectionRequired == 0
	}
})
