// Package httpheader shares request header rules across the SDK, CLI and schema validator.
package httpheader

import (
	"errors"
	"fmt"
	"strings"
)

// Validate checks an application-supplied request header.
func Validate(name, value string) error {
	if !ValidToken(name) || !ValidValue(value) {
		return errors.New("ytr: invalid request header")
	}

	switch strings.ToLower(name) {
	case "authorization", "x-org-id", "x-cloud-org-id", "host", "content-type", "content-length", "transfer-encoding":
		return fmt.Errorf("ytr: header %s is managed by the client", name)
	}

	return nil
}

// ValidToken checks HTTP token syntax, also used in Link parameters.
func ValidToken(name string) bool {
	if name == "" {
		return false
	}

	for _, ch := range name {
		if !strings.ContainsRune("!#$%&'*+-.^_`|~0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", ch) {
			return false
		}
	}

	return true
}

// ValidValue rejects control bytes in SDK header values.
func ValidValue(s string) bool {
	for _, v := range []byte(s) {
		if v < 32 || v == 127 {
			return false
		}
	}

	return true
}

// ValidFilename checks a quoted multipart filename, which permits horizontal tabs.
func ValidFilename(name string) bool {
	return name != "" && ValidValue(strings.ReplaceAll(name, "\t", " "))
}
