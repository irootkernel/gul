package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// The native harness writes this closed attestation only after checking the
// separately approved disposable OS account. It grants no execution permission.
const DisposableAccountFile = ".gul-disposable-runner.json"

type disposableAccount struct {
	Schema     string `json:"schema"`
	Home       string `json:"home"`
	MasterUID  int    `json:"master_uid"`
	RunnerUID  int    `json:"runner_uid"`
	Disposable bool   `json:"disposable"`
}

func decodeDisposableAccount(body []byte, home string, uid int) error {
	var claim disposableAccount
	decoder := json.NewDecoder(bytes.NewReader(body))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return ErrIdentity
	}
	allowed := map[string]bool{"schema": true, "home": true, "master_uid": true, "runner_uid": true, "disposable": true}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		token, err = decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || !allowed[key] || fields[key] != nil {
			return ErrIdentity
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return ErrIdentity
		}
		fields[key] = value
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') || len(fields) != len(allowed) || decoder.Decode(new(any)) != io.EOF {
		return ErrIdentity
	}
	checked, err := json.Marshal(fields)
	if err != nil || json.Unmarshal(checked, &claim) != nil {
		return ErrIdentity
	}
	if claim.Schema != "gul.disposable-native-account/v1" || !claim.Disposable || claim.Home != home || claim.RunnerUID != uid || claim.MasterUID == uid || claim.MasterUID < 1 || uid < 501 {
		return ErrIdentity
	}
	return nil
}
func validateDisposableAccount(home string, uid int) error {
	file := filepath.Join(home, DisposableAccountFile)
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 4096 {
		return ErrIdentity
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(uid) {
		return ErrIdentity
	}
	body, err := os.ReadFile(file)
	if err != nil {
		return ErrIdentity
	}
	return decodeDisposableAccount(body, home, uid)
}
