//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework LocalAuthentication -framework Security
#include <stdlib.h>

int approve_linkedin_post(const char *name, const char *author, const char *visibility, const char *body);
int write_linkedin_session(const void *data, size_t length);
int read_linkedin_session(void **data_out, size_t *length_out);
int delete_linkedin_session(void);
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"
)

const nativeSupported = true

func init() {
	// AppKit requires that the preview run on the process's main OS thread.
	runtime.LockOSThread()
}

func approvePost(p postPreview) error {
	name := C.CString(p.Member.Name)
	defer C.free(unsafe.Pointer(name))
	author := C.CString(p.Member.author())
	defer C.free(unsafe.Pointer(author))
	visibility := C.CString(p.Visibility)
	defer C.free(unsafe.Pointer(visibility))
	body := C.CString(p.Text)
	defer C.free(unsafe.Pointer(body))

	switch C.approve_linkedin_post(name, author, visibility, body) {
	case 0:
		return nil
	case 1:
		return errors.New("Touch ID is unavailable in this macOS session")
	case 2:
		return errors.New("approval canceled or declined")
	case 3:
		return errors.New("approval timed out")
	default:
		return errors.New("could not display the post for approval")
	}
}

func writeCredential(data []byte) error {
	buffer := C.CBytes(data)
	defer C.free(buffer)
	if status := C.write_linkedin_session(buffer, C.size_t(len(data))); status != 0 {
		return fmt.Errorf("save LinkedIn session in macOS Keychain (OSStatus %d)", status)
	}
	return nil
}

func readCredential() ([]byte, error) {
	var data unsafe.Pointer
	var length C.size_t
	switch status := C.read_linkedin_session(&data, &length); status {
	case 0:
		defer C.free(data)
		return C.GoBytes(data, C.int(length)), nil
	case -25300: // errSecItemNotFound
		return nil, errNoSession
	default:
		return nil, fmt.Errorf("read LinkedIn session from macOS Keychain (OSStatus %d)", status)
	}
}

func deleteCredential() error {
	if status := C.delete_linkedin_session(); status != 0 {
		return fmt.Errorf("remove LinkedIn session from macOS Keychain (OSStatus %d)", status)
	}
	return nil
}
