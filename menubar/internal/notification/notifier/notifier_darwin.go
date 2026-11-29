//go:build darwin

package notifier

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework UserNotifications
#include <stdlib.h>
#include "notifier_darwin.h"
*/
import "C"

import (
	"unsafe"

	"github.com/8thlight-daveloper/landline/menubar/internal/menu/session"
)

type Center struct{}

func (Center) Show(notification session.Notification) {
	title, body := C.CString(notification.Title), C.CString(notification.Body)
	defer C.free(unsafe.Pointer(title))
	defer C.free(unsafe.Pointer(body))
	C.LandlineNotify(title, body)
}
