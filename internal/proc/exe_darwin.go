package proc

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <libproc.h>
#include <sys/proc_info.h>
#include <CoreFoundation/CoreFoundation.h>

static int cm_program(const char *bundle, char *path, int size) {
	CFURLRef url = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)bundle, strlen(bundle), true);
	if (url == NULL) {
		return 0;
	}
	CFBundleRef b = CFBundleCreate(NULL, url);
	CFRelease(url);
	if (b == NULL) {
		return 0;
	}
	int ok = 0;
	CFURLRef exe = CFBundleCopyExecutableURL(b);
	if (exe != NULL) {
		ok = CFURLGetFileSystemRepresentation(exe, true, (UInt8 *)path, size);
		CFRelease(exe);
	}
	CFRelease(b);
	return ok;
}
*/
import "C"

import (
	"path/filepath"
	"strings"
	"unsafe"
)

const appSuffix = ".app"

func Executable(pid int) (string, bool) {
	var buf [C.PROC_PIDPATHINFO_MAXSIZE]C.char
	if pid <= 0 || C.proc_pidpath(C.int(pid), unsafe.Pointer(&buf[0]), C.uint32_t(len(buf))) <= 0 {
		return "", false
	}
	return C.GoString(&buf[0]), true
}

func BundleOf(executable string) string {
	for dir := filepath.Dir(executable); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if strings.HasSuffix(dir, appSuffix) {
			return dir
		}
	}
	return ""
}

func BundleProgram(bundle string) (string, bool) {
	path := C.CString(bundle)
	defer C.free(unsafe.Pointer(path))
	var buf [C.MAXPATHLEN]C.char
	if C.cm_program(path, &buf[0], C.int(len(buf))) == 0 {
		return "", false
	}
	return C.GoString(&buf[0]), true
}
