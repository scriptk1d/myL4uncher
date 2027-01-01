//go:build !linux && !windows && !darwin

package screencap

import (
	"errors"
	"image"
)

func writeImageToClipboardNative(_ *image.NRGBA, pngBytes []byte, primaryFallback func([]byte) error) error {
	if primaryFallback != nil {
		return primaryFallback(pngBytes)
	}
	return errors.New("clipboard image write is not supported on this platform")
}

func writeFileToClipboardNative(absPath string, primaryFallback func(...string) error) error {
	if primaryFallback != nil {
		return primaryFallback(absPath)
	}
	return errors.New("clipboard file write is not supported on this platform")
}

func readImageFromClipboardNative() ([]byte, error) {
	return nil, errors.New("no image in clipboard")
}

func readTextFromClipboardNative() (string, error) {
	return "", errors.New("no text in clipboard")
}
