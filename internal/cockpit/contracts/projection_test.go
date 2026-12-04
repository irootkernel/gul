package contracts

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

func remoteFixture(t *testing.T, got ReadResult) string {
	t.Helper()
	raw, err := ProjectRemote(got)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestProjectRemoteDeniesReadEvenWhenDTOExists(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolSanho, ID: "state --all", Profile: ProfileSanho, Schemas: []string{sanhoStateSchema}}
	got := readFixture(t, reg, `{"home":"/private/sanho","workspaces":[]}`, new(0))
	if _, registered := remoteProjections[projectionKey{reg.Tool, reg.ID, sanhoStateSchema}]; !registered {
		t.Fatal("fixture does not exercise a registered DTO")
	}
	if raw, err := ProjectRemote(got); !errors.Is(err, ErrRemoteProjection) || raw != nil {
		t.Fatalf("overrode remote:false: %s %v", raw, err)
	}
	reg.Remote = true
	for _, wrong := range []struct{ read, schema string }{{"unregistered", sanhoStateSchema}, {reg.ID, "sanho.state/v2"}} {
		reg.ID, reg.Schemas = wrong.read, []string{wrong.schema}
		got := readFixture(t, reg, `{"workspaces":[]}`, new(0))
		if raw, err := ProjectRemote(got); !errors.Is(err, ErrRemoteProjection) || raw != nil {
			t.Fatalf("rendered unknown DTO: %s %v", raw, err)
		}
	}
}

func TestProjectSanhoStripsNestedPrivatePathsAndURLs(t *testing.T) {
	for _, tc := range []struct{ read, schema, data, want string }{
		{"status", sanhoStatusSchema,
			`{"project":"gul","workspace_id":"/PRIVATE","canonical":{"head":"h","publication_url":"ssh://PRIVATE"},"siblings":[{"base_commit":"c","actor_email":"PRIVATE@example.com","workspace_id":"/PRIVATE"}],"future":{"actor_email":"PRIVATE"}}`,
			`{"canonical":{"head":"h"},"project":"gul","siblings":[{"base_commit":"c"}]}`},
		{"log", sanhoLogSchema,
			`{"branch":"main","entries":[{"commit":"doc","subject":"update","source":{"workspace_id":"/PRIVATE","application_commit":"app","repository":"gul","actor_email":"PRIVATE"}}]}`,
			`{"branch":"main","entries":[{"commit":"doc","source":{"application_commit":"app","repository":"gul"},"subject":"update"}]}`},
		{"state --all", sanhoStateSchema,
			`{"scope":"gul","home":"/PRIVATE","projects":[{"name":"gul","docs_repo_url":"ssh://PRIVATE"}],"workspaces":[{"project":"gul","local_path":"/PRIVATE","actor_email":"PRIVATE","workspace_id":"gul:/PRIVATE"}]}`,
			`{"projects":[{"name":"gul"}],"scope":"gul","workspaces":[{"project":"gul"}]}`},
	} {
		t.Run(tc.read, func(t *testing.T) {
			reg := ReadRegistration{Tool: domain.ToolSanho, ID: tc.read, Profile: ProfileSanho, Schemas: []string{tc.schema}, Remote: true}
			got := readFixture(t, reg, tc.data, new(0))
			if !bytes.Contains(got.LocalData(), []byte("PRIVATE")) || remoteFixture(t, got) != tc.want {
				t.Fatalf("local=%s remote=%s", got.LocalData(), remoteFixture(t, got))
			}
		})
	}
}

func TestProjectGaebokchiAccountIsEscapedText(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolGaebokchi, ID: "", Profile: ProfileGaebokchi,
		Schemas: []string{usageSchema}, Remote: true}
	got := readFixture(t, reg, `{"results":[{"target_id":"t","provider":"claude","account":"<b>A&B</b>","status":"ok","used_percent":30,"credential":"PRIVATE","reset_at":{"token":"PRIVATE"}}]}`, new(0))
	want := `{"results":[{"account":"\u003cb\u003eA\u0026B\u003c/b\u003e","provider":"claude","status":"ok","target_id":"t","used_percent":30}]}`
	if raw := remoteFixture(t, got); raw != want {
		t.Fatalf("usage DTO: %s", raw)
	}
}

func TestProjectMulgaeAndPodwayKeepNativePrivateFieldsOnMac(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolMulgae, ID: "status", Profile: ProfileAquarium,
		Schemas: []string{"mulgae.run-status/v1"}, Remote: true}
	got := readFixture(t, reg, `{"schema":"mulgae.run-status/v1","tool_version":"v1","source":{"revision":"r"},
 "data":{"run_id":"r1","ci_decision":"pass","omitted_count":2,"findings":[{"detail":"PRIVATE finding"}],
 "role_reports":["PRIVATE role"],"excerpt":"PRIVATE excerpt","requirements":[{"content":"PRIVATE requirement"}],
 "reasons":[{"code":"R","message":"PRIVATE reason","future":"PRIVATE"}]}}`, new(0))
	if raw := remoteFixture(t, got); raw != `{"ci_decision":"pass","omitted_count":2,"reasons":[{"code":"R"}],"run_id":"r1"}` ||
		strings.Count(string(got.LocalData()), "PRIVATE") != 6 {
		t.Fatalf("Mulgae local=%s remote=%s", got.LocalData(), raw)
	}
	got = readFixture(t, podwayRead(), podwayResponse, new(0))
	if raw := remoteFixture(t, got); raw != `{"active_items_total":3,"schema":"podway.observation-result/v6","status":{"schema":"podway.compact-status-result/v5","session":{"id":"session","lifecycle":"running"}}}` ||
		!strings.Contains(string(got.LocalData()), `"argv":["--worktree","/private/workspace"]`) ||
		!strings.Contains(string(got.LocalWorkspace()), `"root":"/private/workspace"`) {
		t.Fatalf("Podway local=%s workspace=%s remote=%s", got.LocalData(), got.LocalWorkspace(), raw)
	}
	if !bytes.Contains(got.LocalData(), []byte(`"next_page_token":"page"`)) {
		t.Fatal("Podway fixture must include a native continuation token")
	}
	for _, remote := range []bool{false, true} {
		raw, err := ProjectCLIRead(got, remote)
		if err != nil || bytes.Contains(raw, []byte(`"next_page_token"`)) {
			t.Fatalf("Podway CLI browser output (remote=%t) = %s, %v", remote, raw, err)
		}
	}
}

func TestMulgaePrivateReadsHaveNoRemoteDTO(t *testing.T) {
	for _, read := range []string{"read-finding", "read-report", "excerpt", "requirements"} {
		reg := ReadRegistration{Tool: domain.ToolMulgae, ID: read, Profile: ProfileAquarium,
			Schemas: []string{"mulgae." + read + "/v1"}, Remote: true}
		got := readFixture(t, reg, `{"schema":"mulgae.`+read+`/v1","tool_version":"v1","source":{"revision":"r"},"data":{"content":"PRIVATE"}}`, new(0))
		if raw, err := ProjectRemote(got); !errors.Is(err, ErrRemoteProjection) || raw != nil {
			t.Fatalf("rendered private %s output: %s %v", read, raw, err)
		}
	}
}

const haepariBatch = `{"events":[
 {"cursor":1,"job_id":"j","kind":"finished","payload":{"verdict":"pass","reason":"<done>","request_key":"PRIVATE"}},
 {"cursor":2,"job_id":"j","kind":"interrupted","payload":{"from":"running","reason":"aq:haepari:lock-request:PRIVATE"}},
 {"cursor":3,"job_id":"j","kind":"recovery_intent","payload":{"mutation_key":"PRIVATE","reason":"PRIVATE"}},
 {"cursor":4,"job_id":"j","kind":"future","payload":{"grant_id":"PRIVATE","context_refs":["aq:haepari:lock-request:PRIVATE"]}}],
 "more":true,"next_cursor":4,"current_cursor":5,
 "snapshot":{"job_id":"j","job_state":"running","grant_id":"PRIVATE","admission":{"request_key":"PRIVATE"}},
 "resync":{"job_id":"j","event_cursor":4,"plan_token":"PRIVATE","page_token":"PRIVATE","request_id":"PRIVATE"}}
`

func TestHaepariEventProjectionSharedByMacAndRemote(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolHaepari, ID: "events", Profile: ProfileHaepari,
		Schemas: []string{haepariSchema, observerSchema}, Remote: true}
	inputs := map[string]string{
		"page":     `{"schema":"haepari.envelope/v1","operation":"events","ok":true,"data":` + haepariBatch + "}",
		"observer": `{"schema":"haepari.observer/v1","type":"page","job_id":"j","cursor":4,"events":` + haepariBatch + "}",
		"resync":   `{"schema":"haepari.observer/v1","type":"resync","job_id":"j","cursor":4,"events":` + haepariBatch + "}",
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			got := readFixture(t, reg, input, nil)
			mac, remote := string(got.LocalData()), remoteFixture(t, got)
			if mac != remote || strings.Contains(remote, "PRIVATE") ||
				strings.Contains(remote, "aq:haepari:lock-request:") || strings.Count(remote, `"payload":`) != 2 {
				t.Fatalf("Mac=%s remote=%s", mac, remote)
			}
			for _, want := range []string{`"cursor":3,"job_id":"j","kind":"recovery_intent"`, `"kind":"future"`,
				`"more":true`, `"next_cursor":4`, `"current_cursor":5`, `"resync":{"event_cursor":4,"job_id":"j"}`,
				`"reason":"\u003cdone\u003e"`, `"payload":{"from":"running"}`} {
				if !strings.Contains(remote, want) {
					t.Errorf("missing %s from %s", want, remote)
				}
			}
		})
	}
}

func TestHaepariLocalEventProjectionWithRemoteDisabled(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolHaepari, ID: "events", Profile: ProfileHaepari,
		Schemas: []string{haepariSchema, observerSchema}}
	const batch = `{"snapshot":{"job_id":"j","job_revision":2,"mutation_key":"M"},"current_cursor":7,
		"events":[{"cursor":6,"job_id":"j","kind":"recovery_intent","payload":{"mutation_key":"M"}},
		{"cursor":7,"job_id":"j","kind":"finished","payload":{"verdict":"passed","mutation_key":"M"}}]}`
	for _, input := range []string{
		`{"schema":"haepari.envelope/v1","ok":true,"operation":"events","data":` + batch + `}`,
		`{"schema":"haepari.observer/v1","type":"page","job_id":"j","cursor":7,"events":` + batch + `}`,
	} {
		got := readFixture(t, reg, input, nil)
		local := string(got.LocalData())
		if strings.Contains(local, "mutation_key") || !strings.Contains(local, `"job_revision":2`) ||
			!strings.Contains(local, `"verdict":"passed"`) || !strings.Contains(local, `"kind":"recovery_intent"`) {
			t.Fatalf("incorrect local event DTO: %s", local)
		}
		if raw, err := ProjectRemote(got); !errors.Is(err, ErrRemoteProjection) || raw != nil {
			t.Fatalf("remote:false bypass: %s %v", raw, err)
		}
	}
}

func TestHaepariProjectionStripsPathsInWrappedReasons(t *testing.T) {
	const raw = `{"schema":"haepari.observer/v1","type":"page","reason":"at </Users/example/private>",
		"events":{"events":[{"kind":"interrupted","payload":{"from":"running","reason":"(/Users/a/b)"}}]}}`
	read := readFixture(t, ReadRegistration{Tool: domain.ToolHaepari, ID: "events", Profile: ProfileHaepari,
		Remote: true, Schemas: []string{observerSchema}}, raw, nil)
	for _, data := range []string{string(read.LocalData()), remoteFixture(t, read)} {
		if strings.Contains(data, "reason") || !strings.Contains(data, `"from":"running"`) {
			t.Fatalf("incorrect Haepari display fields: %s", data)
		}
	}
}

func TestHaeryongLibraryProjectsSafeDTOs(t *testing.T) {
	raw := []byte(`{"request_id":"fixture","data":{"items":[{"document_id":"doc","title":"<img src=x>","versions_url":"http://127.0.0.1:9000/internal","native_path":"/private/profile","bearer":"secret"}],"next_cursor":"opaque/+="}}`)
	for _, remote := range []bool{false, true} {
		reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: "library-documents", Profile: ProfileHaeryong,
			Schemas: []string{HaeryongLibrarySchema}, Remote: remote}
		read, err := DecodeRead(reg, ReadInput{HTTPStatus: 200, Body: raw})
		if err != nil {
			t.Fatal(err)
		}
		projected, err := ProjectHaeryongLibrary(read)
		if err != nil || string(projected) != `{"items":[{"document_id":"doc","title":"\u003cimg src=x\u003e"}],"next_cursor":"opaque/+="}` {
			t.Fatalf("remote=%t: %s (%v)", remote, projected, err)
		}
	}
	reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: "library-capabilities", Profile: ProfileHaeryong, Schemas: []string{HaeryongLibrarySchema}}
	read, err := DecodeRead(reg, ReadInput{HTTPStatus: 200, Body: []byte(`{"request_id":"fixture","data":{"library_id":"library","api_version":"1.0","features":{"ai":false,"search":true,"secret":{"token":"private"}}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := ProjectHaeryongLibrary(read); err != nil || string(data) != `{"api_version":"1.0","features":{"ai":false,"search":true},"library_id":"library"}` {
		t.Fatalf("capabilities: %s (%v)", data, err)
	}
}

func TestHaeryongLibraryAnnotationProjectsBodyReferenceAsFlag(t *testing.T) {
	raw := []byte(`{"request_id":"fixture","data":{"items":[
		{"annotation_id":"ref","body":null,"selected_text":"excerpt","body_ref":{"content_url":"http://127.0.0.1/private","path":"/private/body"}},
		{"annotation_id":"inline","body":"note","body_ref":null}],"next_cursor":null}}`)
	const want = `{"items":[{"annotation_id":"ref","body":null,"has_body_ref":true,"selected_text":"excerpt"},{"annotation_id":"inline","body":"note","selected_text":null}],"next_cursor":null}`
	for _, remote := range []bool{false, true} {
		reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: "library-annotations", Profile: ProfileHaeryong,
			Schemas: []string{HaeryongLibrarySchema}, Remote: remote}
		read, err := DecodeRead(reg, ReadInput{HTTPStatus: 200, Body: raw})
		if err != nil {
			t.Fatal(err)
		}
		if data, err := ProjectHaeryongLibrary(read); err != nil || string(data) != want {
			t.Fatalf("remote=%t annotation projection: %s (%v)", remote, data, err)
		}
	}
}

func TestHaeryongLibraryAnnotationR309Parity(t *testing.T) {
	const version = "f18e8662-8647-44b4-93bf-dc3e51016f17"
	const operation = "library-annotations"
	reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: operation, Profile: ProfileHaeryong,
		Schemas: []string{HaeryongLibrarySchema}, Remote: true}
	for _, tc := range []struct {
		name, body, selected, query, fragment, reason string
	}{
		{"host path", "Memo /Users/fixture/body", `C:\fixture\selection`, "chapter=/Volumes/fixture/query", "/private/fixture/fragment", "~/fixture/reason"},
		{"URL", "file:///tmp/fixture/body", "file:%2F%2F%2Ftmp%2Ffixture%2Fselection", "from=https://example.com/query", "https://example.com/fragment", "https://example.com/reason"},
		{"control character", "memo\x00", "selection\x1b", "mode=read\x7f", "part\x00", "region\x01"},
		{"clean", "메모와 ASCII text\n둘째 줄", "Selected 한국어 text", "chapter=two&mode=read", "part-2", "region_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			anchor := object{"version_id": version, "page_path": "index.html", "page_query": tc.query, "page_fragment": tc.fragment}
			reason := object{"status": "unresolved", "reason": tc.reason}
			note := object{"annotation_id": "e08ee27c-cce4-47c1-a80b-150d7df2ad21", "body": tc.body, "selected_text": tc.selected,
				"anchor": anchor, "original_anchor": anchor, "resolution": reason, "etag": `"note-v1"`,
				"body_ref": nil, "context_ref": nil, "deleted_at": nil}
			doc := object{"items": []object{note}, "next_cursor": nil}
			read, err := DecodeRead(reg, ReadInput{HTTPStatus: 200, Body: rawJSON(object{"data": doc, "request_id": "fixture"})})
			if err != nil {
				t.Fatal(err)
			}
			invoke, invokeErr := ProjectHaeryongLibrary(read)
			console, consoleErr := ConsoleProject(operation, version, "", read.data.(object))

			delete(note, "body_ref")
			delete(note, "context_ref")
			editability := "editable"
			if tc.name != "clean" {
				note["body"], note["selected_text"] = nil, nil
				anchor["page_query"], anchor["page_fragment"] = "", ""
				delete(reason, "reason")
				editability = "protected"
			}
			if invokeErr != nil || !bytes.Equal(invoke, rawJSON(doc)) {
				t.Fatalf("Cockpit.Invoke projection: %s (%v)", invoke, invokeErr)
			}
			note["editability"] = editability
			if consoleErr != nil || !bytes.Equal(console, rawJSON(doc)) {
				t.Fatalf("Library.Console projection: %s (%v)", console, consoleErr)
			}
		})
	}
}

func TestHaeryongLibraryProjectsMIMETypeAndUnicodeRegion(t *testing.T) {
	for _, tc := range []struct{ operation, data string }{
		{"library-file", `{"kind":"file","media_type":"text/plain; charset=utf-8","path":"docs/file"}`},
		{"library-annotations", `{"items":[{"anchor":{"page_path":"index.html","region_id":"본문-段落","version_id":"version"},"annotation_id":"note","body":null,"selected_text":null}],"next_cursor":null}`},
		{"library-annotations", `{"items":[{"anchor":{"page_path":"index.html","region_id":"본문..요약","version_id":"version"},"annotation_id":"note","body":null,"selected_text":null}],"next_cursor":null}`},
	} {
		t.Run(tc.operation, func(t *testing.T) {
			reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: tc.operation, Profile: ProfileHaeryong,
				Schemas: []string{HaeryongLibrarySchema}, Remote: true}
			raw := []byte(`{"data":` + tc.data + `,"request_id":"fixture"}`)
			read, err := DecodeRead(reg, ReadInput{HTTPStatus: 200, Body: raw})
			if err != nil {
				t.Fatal(err)
			}
			if out, err := ProjectRemote(read); err != nil || string(out) != tc.data {
				t.Fatalf("projected DTO: %s (%v)", out, err)
			}
		})
	}
}

func TestHaeryongLibraryRejectsStructuredHostPaths(t *testing.T) {
	for _, tc := range []struct{ name, operation, data string }{
		{"storage state", "library-status", `{"storage":{"state":"/Users/PRIVATE_STORAGE","ready":true}}`},
		{"etag", "library-file", `{"path":"docs/file","kind":"file","etag":"\"/Volumes/PRIVATE_ETAG\""}`},
		{"latest version", "library-document", `{"document_id":"doc","latest_version_id":"C:\\PRIVATE_ID"}`},
		{"MIME host path", "library-file", `{"path":"docs/file","media_type":"/Users/PRIVATE_MEDIA"}`},
		{"MIME URL", "library-file", `{"path":"docs/file","media_type":"https://example.com/private"}`},
		{"MIME extra slash", "library-file", `{"path":"docs/file","media_type":"text/plain/private"}`},
		{"MIME backslash", "library-file", `{"path":"docs/file","media_type":"text/plain; name=\"PRIVATE\\file\""}`},
		{"MIME control", "library-file", `{"path":"docs/file","media_type":"text/plain\t"}`},
		{"MIME encoded path", "library-file", `{"path":"docs/file","media_type":"text/plain; name*=utf-8''%2FPRIVATE_MEDIA"}`},
		{"region host path", "library-annotations", `{"items":[{"annotation_id":"note","anchor":{"region_id":"/Volumes/PRIVATE_REGION"}}],"next_cursor":null}`},
		{"region backslash", "library-annotations", `{"items":[{"annotation_id":"note","anchor":{"region_id":"private\\region"}}],"next_cursor":null}`},
		{"region traversal", "library-annotations", `{"items":[{"annotation_id":"note","anchor":{"region_id":".."}}],"next_cursor":null}`},
		{"region control", "library-annotations", `{"items":[{"annotation_id":"note","anchor":{"region_id":"region\u0000"}}],"next_cursor":null}`},
		{"region scheme", "library-annotations", `{"items":[{"annotation_id":"note","anchor":{"region_id":"file:PRIVATE_REGION"}}],"next_cursor":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"data":` + tc.data + `,"request_id":"fixture"}`)
			reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: tc.operation, Profile: ProfileHaeryong,
				Schemas: []string{HaeryongLibrarySchema}, Remote: true}
			read, err := DecodeRead(reg, ReadInput{HTTPStatus: 200, Body: raw})
			if err != nil {
				t.Fatal(err)
			}
			if out, err := ProjectRemote(read); err == nil || out != nil {
				t.Fatalf("accepted invalid structured field: %s", out)
			}
		})
	}
}
