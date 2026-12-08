//go:build !darwin || !cgo

package main

import "errors"

const nativeSupported = false

var errMacOS = errors.New("requires macOS and a build with cgo enabled")

func approvePost(postPreview) error   { return errMacOS }
func writeCredential([]byte) error    { return errMacOS }
func readCredential() ([]byte, error) { return nil, errMacOS }
func deleteCredential() error         { return errMacOS }
