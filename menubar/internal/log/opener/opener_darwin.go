//go:build darwin

package opener

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>
#include "opener_darwin.h"
*/
import "C"

import (
	"errors"
	"unsafe"
)

type Console struct{}

func (Console) Open(path string) error {
	text := C.CString(path)
	defer C.free(unsafe.Pointer(text))
	if C.LandlineOpenInConsole(text) != 1 {
		return errors.New("macOS did not open the file in Console")
	}
	return nil
}
