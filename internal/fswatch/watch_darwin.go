package fswatch

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

const (
	flagFileEvents = 0x00000010 // kFSEventStreamCreateFlagFileEvents
	sinceNow       = ^uint64(0) // kFSEventStreamEventIdSinceNow
	cfUTF8         = 0x08000100 // kCFStringEncodingUTF8

	// every is how often awaitFolders looks.
	every = 2 * time.Second
)

var lib struct {
	once sync.Once
	err  error

	create     func(alloc, callback uintptr, context *streamContext, paths uintptr, since uint64, latency float64, flags uint32) uintptr
	setQueue   func(stream, queue uintptr)
	start      func(stream uintptr) bool
	stop       func(stream uintptr)
	invalidate func(stream uintptr)
	release    func(stream uintptr)

	cfString  func(alloc uintptr, s string, encoding uint32) uintptr
	cfArray   func(alloc uintptr, values *uintptr, n int, callbacks uintptr) uintptr
	cfRelease func(ref uintptr)
	cfTypes   uintptr // kCFTypeArrayCallBacks

	syncF func(queue, context, work uintptr) // dispatch_sync_f

	// queue is the one serial queue all streams call back on, callback the
	// one function they call, and nothing one that does nothing. A callback
	// from C is never freed, so they are made once.
	queue, callback, nothing uintptr
}

// streamContext is FSEventStreamContext. FSEvents copies it, and gives info
// back with each event.
type streamContext struct {
	version, info, retain, release, describe uintptr
}

// streams are the signals of the running streams, by their context's info:
// a number, as Go's pointers are not for C to keep.
var streams = struct {
	sync.Mutex
	last   uintptr
	signal map[uintptr]func()
}{signal: map[uintptr]func(){}}

func load() error {
	lib.once.Do(func() {
		cs, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			lib.err = err
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			lib.err = err
			return
		}
		if lib.cfTypes, lib.err = purego.Dlsym(cf, "kCFTypeArrayCallBacks"); lib.err != nil {
			return
		}
		purego.RegisterLibFunc(&lib.create, cs, "FSEventStreamCreate")
		purego.RegisterLibFunc(&lib.setQueue, cs, "FSEventStreamSetDispatchQueue")
		purego.RegisterLibFunc(&lib.start, cs, "FSEventStreamStart")
		purego.RegisterLibFunc(&lib.stop, cs, "FSEventStreamStop")
		purego.RegisterLibFunc(&lib.invalidate, cs, "FSEventStreamInvalidate")
		purego.RegisterLibFunc(&lib.release, cs, "FSEventStreamRelease")
		purego.RegisterLibFunc(&lib.cfString, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&lib.cfArray, cf, "CFArrayCreate")
		purego.RegisterLibFunc(&lib.cfRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&lib.syncF, purego.RTLD_DEFAULT, "dispatch_sync_f")
		var newQueue func(label string, attr uintptr) uintptr
		purego.RegisterLibFunc(&newQueue, purego.RTLD_DEFAULT, "dispatch_queue_create")
		lib.callback = purego.NewCallback(events)
		lib.nothing = purego.NewCallback(func(uintptr) {})
		if lib.queue = newQueue("gocast.fswatch", 0); lib.queue == 0 {
			lib.err = errors.New("fswatch: no dispatch queue")
		}
	})
	return lib.err
}

// events is the FSEventStreamCallback. What changed does not matter, nor
// whether FSEvents left some out: the caller looks at everything.
func events(_, info, _, _, _, _ uintptr) {
	streams.Lock()
	signal := streams.signal[info]
	streams.Unlock()
	if signal != nil {
		signal()
	}
}

// watch calls signal, on FSEvents' queue, when something changed at or
// below paths.
func watch(paths []string, latency time.Duration, signal func()) (func(), error) {
	if err := load(); err != nil {
		return nil, err
	}
	var missing []string // the folders of paths that are not there
	refs := make([]uintptr, 0, len(paths))
	defer func() {
		for _, r := range refs {
			lib.cfRelease(r)
		}
	}()
	for _, p := range paths {
		path, parent, err := resolve(p)
		if err != nil {
			return nil, err
		}
		if !parent {
			missing = append(missing, filepath.Dir(path))
		}
		ref := lib.cfString(0, path, cfUTF8)
		if ref == 0 {
			return nil, errors.New("fswatch: no CFString for " + path)
		}
		refs = append(refs, ref)
	}
	array := lib.cfArray(0, &refs[0], len(refs), lib.cfTypes)
	if array == 0 {
		return nil, errors.New("fswatch: no CFArray")
	}
	defer lib.cfRelease(array)

	streams.Lock()
	streams.last++
	id := streams.last
	streams.signal[id] = signal
	streams.Unlock()
	forget := func() {
		streams.Lock()
		delete(streams.signal, id)
		streams.Unlock()
	}
	context := &streamContext{info: id}
	stream := lib.create(0, lib.callback, context, array, sinceNow, latency.Seconds(), flagFileEvents)
	runtime.KeepAlive(context)
	if stream == 0 {
		forget()
		return nil, errors.New("fswatch: FSEventStreamCreate failed")
	}
	lib.setQueue(stream, lib.queue)
	end := func() {
		lib.invalidate(stream)
		// A callback may still run: it is over once the queue comes to this.
		lib.syncF(lib.queue, 0, lib.nothing)
		lib.release(stream)
		forget()
	}
	if !lib.start(stream) {
		end()
		return nil, errors.New("fswatch: FSEventStreamStart failed")
	}
	done := make(chan struct{})
	if len(missing) > 0 {
		go awaitFolders(missing, signal, done)
	}
	return func() {
		close(done)
		lib.stop(stream)
		end()
	}, nil
}

// awaitFolders calls signal as each of folders appears, till done. FSEvents
// tells by its name when a path appears, but nothing when a folder above it
// is moved into place with the path in it already; its WatchRoot flag, meant
// for that, misses some moves. So for a path whose folder is not there,
// which is rare, this looks.
func awaitFolders(folders []string, signal func(), done <-chan struct{}) {
	t := time.NewTicker(every)
	defer t.Stop()
	for len(folders) > 0 {
		select {
		case <-done:
			return
		case <-t.C:
		}
		folders = slices.DeleteFunc(folders, func(f string) bool {
			_, err := os.Lstat(f)
			if err == nil {
				signal()
			}
			return err == nil
		})
	}
}

// resolve is path without symbolic links, as FSEvents names what changes:
// it does so itself only for a path that is there. parent reports whether
// the folder it is in is there.
func resolve(path string) (resolved string, parent bool, err error) {
	path, err = filepath.Abs(path)
	if err != nil {
		return "", false, err
	}
	// rest is the end of path that is not there.
	rest := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		real, err := filepath.EvalSymlinks(dir)
		if err == nil {
			return filepath.Join(real, rest), rest == "" || filepath.Dir(rest) == ".", nil
		}
		if !errors.Is(err, os.ErrNotExist) || dir == filepath.Dir(dir) {
			return "", false, err
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}
