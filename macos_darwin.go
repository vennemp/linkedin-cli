//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework LocalAuthentication -framework Security
#include <readpassphrase.h>
#include <stdlib.h>

int approve_linkedin_post(const char *name, const char *author, const char *visibility, const char *body);
int copy_linkedin_article(const char *text, const char *html);
int write_linkedin_credential(const char *account, const void *data, size_t length);
int read_linkedin_credential(const char *account, void **data_out, size_t *length_out);
int delete_linkedin_credential(const char *account);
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

func copyArticleClipboard(text, html string) error {
	plainText := C.CString(text)
	defer C.free(unsafe.Pointer(plainText))
	formatted := C.CString(html)
	defer C.free(unsafe.Pointer(formatted))
	if C.copy_linkedin_article(plainText, formatted) == 0 {
		return errors.New("could not write article content to the macOS clipboard")
	}
	return nil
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

func promptClientSecret() (string, error) {
	prompt := C.CString("LinkedIn client secret (input hidden): ")
	defer C.free(unsafe.Pointer(prompt))
	buffer := make([]byte, 4096)
	defer clear(buffer)
	if C.readpassphrase(prompt, (*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer)), C.RPP_REQUIRE_TTY) == nil {
		return "", errors.New("could not read the client secret from the terminal")
	}
	secret := C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
	if len(secret) >= len(buffer)-1 {
		return "", errors.New("client secret is too long")
	}
	return secret, nil
}

func writeCredential(account string, data []byte) error {
	key := C.CString(account)
	defer C.free(unsafe.Pointer(key))
	if status := C.write_linkedin_credential(key, unsafe.Pointer(&data[0]), C.size_t(len(data))); status != 0 {
		return fmt.Errorf("save LinkedIn credential in macOS Keychain (OSStatus %d)", status)
	}
	return nil
}

func readCredential(account string) ([]byte, error) {
	key := C.CString(account)
	defer C.free(unsafe.Pointer(key))
	var data unsafe.Pointer
	var length C.size_t
	switch status := C.read_linkedin_credential(key, &data, &length); status {
	case 0:
		defer C.free(data)
		defer clear(unsafe.Slice((*byte)(data), int(length)))
		return C.GoBytes(data, C.int(length)), nil
	case -25300: // errSecItemNotFound
		return nil, errCredentialNotFound
	default:
		return nil, fmt.Errorf("read LinkedIn credential from macOS Keychain (OSStatus %d)", status)
	}
}

func deleteCredential(account string) error {
	key := C.CString(account)
	defer C.free(unsafe.Pointer(key))
	if status := C.delete_linkedin_credential(key); status != 0 {
		return fmt.Errorf("remove LinkedIn credential from macOS Keychain (OSStatus %d)", status)
	}
	return nil
}
