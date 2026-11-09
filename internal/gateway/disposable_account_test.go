package gateway

import (
	"encoding/json"
	"testing"
)

func TestDisposableAccountCannotWaiveActualAccountIsolation(t *testing.T) {
	valid := disposableAccount{Schema: "gul.disposable-native-account/v1", Home: "/Users/disposable", MasterUID: 501, RunnerUID: 502, Disposable: true}
	body, _ := json.Marshal(valid)
	if err := decodeDisposableAccount(body, valid.Home, 502); err != nil {
		t.Fatal(err)
	}
	for _, input := range []struct {
		body []byte
		home string
		uid  int
	}{
		{body, valid.Home, 501}, {body, "/Users/ordinary", 502}, {append(append([]byte{}, body...), []byte("{}")...), valid.Home, 502},
		{[]byte(`{"schema":"gul.disposable-native-account/v1","home":"/Users/disposable","master_uid":502,"runner_uid":502,"disposable":true}`), valid.Home, 502},
		{[]byte(`{"schema":"gul.disposable-native-account/v1","home":"/Users/disposable","master_uid":501,"runner_uid":502,"disposable":true,"waive_home":true}`), valid.Home, 502},
	} {
		if decodeDisposableAccount(input.body, input.home, input.uid) == nil {
			t.Fatal("unsafe actual-account attestation admitted")
		}
	}
}
