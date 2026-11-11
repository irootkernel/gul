//go:build !darwin

package main

import "errors"

func m2KernelProcessIdentity(int) (m2GatewayProcessIdentity, error) {
	return m2GatewayProcessIdentity{}, errors.New("kernel process identity lookup requires darwin")
}
