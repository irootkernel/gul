//go:build !darwin

package main

import "errors"

func nativeProcessArguments(_ int) ([]byte, error) {
	return nil, errors.New("native process HOME capture requires the approved macOS runner")
}
