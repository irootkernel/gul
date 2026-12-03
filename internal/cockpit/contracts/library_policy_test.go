package contracts

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestLibraryPolicySelectsVersionAndIngress(t *testing.T) {
	const version = "10000000-0000-0000-0000-000000000001"
	const other = "10000000-0000-0000-0000-000000000002"
	const shell = "https://gul.fixture.ts.net"
	const remote = "https://gul.fixture.ts.net:24443"
	const remoteOther = "https://gul.fixture.ts.net:24444"
	const local = "http://127.0.0.1:9281"
	const upstream = "http://127.0.0.1:23001"
	const upstreamOther = "http://127.0.0.1:23002"
	makeDescribe := func(locals []string, remotes, upstreams []map[string]string) Describe {
		raw, _ := json.Marshal(map[string]any{"local": locals, "remote": remotes, "upstream": upstreams})
		return Describe{InstanceID: "fixture", OriginBindings: raw, ContentOrigins: []string{local, upstream, upstreamOther, remote, remoteOther}}
	}
	remotes := []map[string]string{{"version_id": version, "origin": remote}, {"version_id": other, "origin": remoteOther}}
	upstreams := []map[string]string{{"version_id": version, "origin": upstream}, {"version_id": other, "origin": upstreamOther}}
	cold := makeDescribe([]string{local}, remotes, upstreams)
	warm := makeDescribe([]string{local, upstream}, remotes, upstreams)
	policy := func(desc Describe, shell, id, binding string, desktop bool) LibraryPolicy {
		t.Helper()
		got, err := SelectLibraryPolicy(desc, shell, id, binding, nil, desktop)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := policy(cold, shell+":443", version, "socket", false)
	if !slices.Equal(first.Origins, []string{remote}) || first.Block != "" ||
		first.Key != policy(warm, shell, version, "socket", false).Key ||
		first.Key == policy(cold, shell, other, "socket", false).Key ||
		first.Key == policy(cold, shell, version, "new-socket", false).Key {
		t.Fatalf("unexpected exact remote policy %+v", first)
	}
	if got := policy(cold, "https://different.fixture.ts.net", version, "socket", false); !got.OtherHost ||
		got.Block != RendererRemoteUnmapped || len(got.Origins) != 0 {
		t.Fatalf("mismatched host %+v", got)
	}
	const desktop = "http://127.0.0.1:17425"
	if got := policy(cold, desktop, version, "socket", true); got.Block != RendererTailnetFirst || len(got.Origins) != 0 {
		t.Fatalf("cold local policy %+v", got)
	}
	if got := policy(warm, desktop, version, "socket", true); !slices.Equal(got.Origins, []string{upstream, local}) || got.Block != "" {
		t.Fatalf("warm local policy %+v", got)
	}
	for _, test := range []struct {
		name     string
		desc     Describe
		reserved []string
	}{
		{"Gul collision", cold, []string{remote}},
		{"missing typed policy", Describe{ContentOrigins: cold.ContentOrigins}, nil},
		{"duplicate flat entry", Describe{InstanceID: "fixture", ContentOrigins: append(slices.Clone(cold.ContentOrigins), remote), OriginBindings: cold.OriginBindings}, nil},
		{"duplicate upstream", makeDescribe([]string{local}, remotes, append(slices.Clone(upstreams), upstreams[0])), nil},
		{"missing upstream", makeDescribe([]string{local}, remotes, upstreams[:1]), nil},
		{"unknown version", makeDescribe([]string{local}, []map[string]string{{"version_id": "version", "origin": remote}}, upstreams), nil},
		{"invalid port", makeDescribe([]string{"http://127.0.0.1:65536"}, remotes, upstreams), nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, err := SelectLibraryPolicy(test.desc, shell, version, "socket", test.reserved, false); err == nil {
				t.Fatalf("malformed or colliding policy accepted: %+v", got)
			}
		})
	}
}
