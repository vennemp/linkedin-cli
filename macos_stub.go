//go:build !darwin || !cgo

package main

import "errors"

const nativeSupported = false

var errMacOS = errors.New("requires macOS and a build with cgo enabled")

func copyArticleClipboard(string, string) error { return errMacOS }
func approvePost(postPreview) error             { return errMacOS }
func promptClientSecret() (string, error)       { return "", errMacOS }
func writeCredential(string, []byte) error      { return errMacOS }
func readCredential(string) ([]byte, error)     { return nil, errMacOS }
func deleteCredential(string) error             { return errMacOS }
