package main

import (
	"debug/buildinfo"
	"errors"
	"runtime/debug"
	"strings"
)

func checkReleaseLifecycleBuild(info *debug.BuildInfo) error {
	release, fault := false, false
	for _, setting := range info.Settings {
		if setting.Key == "-tags" {
			for _, tag := range strings.FieldsFunc(setting.Value, func(r rune) bool { return r == ',' || r == ' ' }) {
				release = release || tag == "release"
				fault = fault || tag == "native_gate_b"
			}
		}
	}
	if !release || fault {
		return errors.New("release lifecycle requires release Gul without compiled native fault seams")
	}
	return nil
}

func checkReleaseLifecycleImage(path string) error {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return err
	}
	return checkReleaseLifecycleBuild(info)
}
