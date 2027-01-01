//go:build !windows && !linux && !darwin

package screencap

import (
	"context"
	"errors"
)

func activeApplicationNative(_ context.Context) (ActiveAppInfo, error) {
	return ActiveAppInfo{}, errors.New("active application query unsupported")
}
