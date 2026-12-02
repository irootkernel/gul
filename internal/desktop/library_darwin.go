//go:build darwin && !ios && !server

package desktop

/*
#include <stdbool.h>
#include <stdlib.h>
bool gulInstallLibrary(void *window, const char *mainOrigin, const char *libraryOrigin);
*/
import "C"

import "unsafe"

func installNativeLibrary(window unsafe.Pointer, mainOrigin, libraryOrigin string) bool {
	if libraryOrigin == "" {
		return true
	}
	main := C.CString(mainOrigin)
	defer C.free(unsafe.Pointer(main))
	library := C.CString(libraryOrigin)
	defer C.free(unsafe.Pointer(library))
	return bool(C.gulInstallLibrary(window, main, library))
}
