//go:build darwin && !ios && !server && !release && gul_test_probe

package desktop

/*
#cgo CFLAGS: -DGUL_TEST_PROBE
#include <stdlib.h>
void gulProbeLibraryMarker(const char *marker);
char *gulProbeLibraryEvaluate(const char *title, const char *script);
*/
import "C"

import "unsafe"

func probeLibraryMarker(marker string) {
	value := C.CString(marker)
	defer C.free(unsafe.Pointer(value))
	C.gulProbeLibraryMarker(value)
}

func probeLibraryEvaluate(title, script string) string {
	window, source := C.CString(title), C.CString(script)
	defer C.free(unsafe.Pointer(window))
	defer C.free(unsafe.Pointer(source))
	result := C.gulProbeLibraryEvaluate(window, source)
	defer C.free(unsafe.Pointer(result))
	return C.GoString(result)
}
