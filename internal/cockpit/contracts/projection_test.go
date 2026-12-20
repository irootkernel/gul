package contracts

import (
	"bytes"
	"encoding/json"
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
	reg := ReadRegistration{Tool: domain.ToolSanho, ID: "status", Profile: ProfileSanho, Schemas: []string{sanhoStatusSchema}}
	got := readFixture(t, reg, `{"canonical":{}}`, new(0))
	if _, registered := remoteProjections[projectionKey{reg.Tool, reg.ID, sanhoStatusSchema}]; !registered {
		t.Fatal("fixture does not exercise a registered DTO")
	}
	if raw, err := ProjectRemote(got); !errors.Is(err, ErrRemoteProjection) || raw != nil {
		t.Fatalf("overrode remote:false: %s %v", raw, err)
	}
	reg.Remote = true
	for _, wrong := range []struct{ read, schema string }{{"unregistered", sanhoStatusSchema}, {reg.ID, "sanho.status/v2"}} {
		reg.ID, reg.Schemas = wrong.read, []string{wrong.schema}
		got := readFixture(t, reg, `{"canonical":{}}`, new(0))
		if raw, err := ProjectRemote(got); !errors.Is(err, ErrRemoteProjection) || raw != nil {
			t.Fatalf("rendered unknown DTO: %s %v", raw, err)
		}
	}
}

func TestSanhoStateIsMacInventoryOnly(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolSanho, ID: "state --all", Profile: ProfileSanho, Schemas: []string{sanhoStateSchema}}
	const native = `{"home":"/private/sanho","projects":[],"workspaces":[]}`
	got := readFixture(t, reg, native, new(0))
	if string(got.LocalData()) != native {
		t.Fatalf("lost native inventory: %s", got.LocalData())
	}
	for _, remote := range []bool{false, true} {
		if raw, err := ProjectCLIRead(got, remote); !errors.Is(err, ErrRemoteProjection) || raw != nil {
			t.Fatalf("browser inventory: %s %v", raw, err)
		}
	}
}

func TestProjectSanhoBrowserDTOs(t *testing.T) {
	const paths = `["docs/guide.md","doc s/a,b.md","한글\nfile.md","~/literal.md"]`
	nativePaths := strings.TrimSuffix(paths, "]") + `,"/PRIVATE/path","http://PRIVATE","HTTPS://PRIVATE","ssh://PRIVATE","file:///PRIVATE","docs/aq:haepari:lock-request:PRIVATE","docs/ghp_PRIVATE.md"]`
	for _, tc := range []struct{ read, schema, data, want string }{
		{"status", sanhoStatusSchema,
			`{"project":"gul","base":null,"workspace_id":"/PRIVATE","canonical":{"head":"h","tree":"t","empty":false,"fetched_ever":true,"data_age_seconds":12,"publication_branch":"main","publication_url":"ssh://PRIVATE"},"relation":{"known":true,"behind":4,"ahead":2},"publication":{"known":false,"pending":false},"sync_preview":{"known":true,"clean":false,"conflicts":PATHS},"working_copy":{"known":true,"docs_clean":false},"local_readiness":{"sync":{"ready":false,"blocked_by":["conflicts"]},"pull":{"ready":true,"blocked_by":[]}},"sync_in_progress":true,"siblings":[{"base_commit":"c","base_tree":"t","vs_mine":"unknown","vs_head":"unknown","last_updated_at":"now","actor_email":"PRIVATE@example.com","workspace_id":"/PRIVATE"}]}`,
			`{"project":"gul","base":null,"canonical":{"head":"h","tree":"t","empty":false,"fetched_ever":true,"data_age_seconds":12,"publication_branch":"main"},"relation":{"known":true,"behind":4,"ahead":2},"publication":{"known":false,"pending":false},"sync_preview":{"known":true,"clean":false,"conflicts":PATHS},"working_copy":{"known":true,"docs_clean":false},"local_readiness":{"sync":{"ready":false,"blocked_by":["conflicts"]},"pull":{"ready":true,"blocked_by":[]}},"sync_in_progress":true,"siblings":[{"base_commit":"c","base_tree":"t","vs_mine":"unknown","vs_head":"unknown","last_updated_at":"now"}]}`},
		{"log", sanhoLogSchema,
			`{"branch":"main","fetched_ever":true,"data_age_seconds":7,"entries":[{"commit":"doc","tree":"t","committed_at":"now","kind":"publish","subject":"fix /PRIVATE race","application_subjects":["fix /PRIVATE race","Update docs/guide.md","token=literal","<b>text</b>","Rotate ghp_PRIVATE","Review aq%3Agaori%3Apage-token%3APRIVATE"],"source":{"workspace_id":"/PRIVATE","application_commit":"app","repository":"/PRIVATE","branch":"docs /PRIVATE","actor_email":"PRIVATE"}},{"subject":"Remove aq:haepari:grant:PRIVATE","source":null},{"subject":"Update docs/guide.md"}]}`,
			`{"branch":"main","fetched_ever":true,"data_age_seconds":7,"entries":[{"commit":"doc","tree":"t","committed_at":"now","kind":"publish","subject":"fix [path redacted] race","application_subjects":["fix [path redacted] race","Update docs/guide.md","token=literal","<b>text</b>"],"source":{"application_commit":"app","repository":"[path redacted]","branch":"docs [path redacted]"}},{"source":null},{"subject":"Update docs/guide.md"}]}`},
		{"preview", sanhoPreviewSchema,
			`{"branch":"main","tip":"app","canonical":{"head":"c","empty":false,"fetched_ever":true,"data_age_seconds":9,"publication_url":"ssh://PRIVATE"},"verdict":"blocked","publishes":false,"blocked":true,"conflicts":PATHS}`,
			`{"branch":"main","tip":"app","canonical":{"head":"c","empty":false,"fetched_ever":true,"data_age_seconds":9},"verdict":"blocked","publishes":false,"blocked":true,"conflicts":PATHS}`},
		{"sync --inspect", sanhoInspectSchema,
			`{"state":"changed","head":"app","note":{"previous_base":{"commit":"b","tree":"t","actor_email":"PRIVATE"},"target":{"commit":"c","tree":"u"},"entry_head":"app","entry_docs_tree":"d","merged_tree":"m","conflicts":PATHS},"checks":[{"name":"docs_clean","state":"failed","reason":"fix /PRIVATE race","paths":PATHS},{"reason":"Expired Bearer PRIVATE"}],"comparison":{"expected_tree":"t","actual_tree":"m","allowed_changes":PATHS,"unexpected_changes":PATHS},"continuation":{"ready":false,"reason":"Blocked by aq:sanho:request-key:PRIVATE","paths":PATHS,"recovery_id":"recovery","detail":"PRIVATE"}}`,
			`{"state":"changed","head":"app","note":{"previous_base":{"commit":"b","tree":"t"},"target":{"commit":"c","tree":"u"},"entry_head":"app","entry_docs_tree":"d","merged_tree":"m","conflicts":PATHS},"checks":[{"name":"docs_clean","state":"failed","reason":"fix [path redacted] race","paths":PATHS},{}],"comparison":{"expected_tree":"t","actual_tree":"m","allowed_changes":PATHS,"unexpected_changes":PATHS},"continuation":{"ready":false,"paths":PATHS,"recovery_id":"recovery"}}`},
		{"sync --inspect", sanhoInspectSchema,
			`{"state":"none","head":null,"note":null,"comparison":null,"checks":[],"continuation":{"ready":false,"reason":"no_sync","paths":[],"recovery_id":null,"detail":"PRIVATE"}}`,
			`{"state":"none","head":null,"note":null,"comparison":null,"checks":[],"continuation":{"ready":false,"reason":"no_sync","paths":[],"recovery_id":null}}`},
	} {
		t.Run(tc.read, func(t *testing.T) {
			reg := ReadRegistration{Tool: domain.ToolSanho, ID: tc.read, Profile: ProfileSanho, Schemas: []string{tc.schema}, Remote: true}
			got := readFixture(t, reg, strings.ReplaceAll(tc.data, "PATHS", nativePaths), new(0))
			want := readFixture(t, reg, strings.ReplaceAll(tc.want, "PATHS", paths), new(0)).LocalData()
			if !bytes.Contains(got.LocalData(), []byte("PRIVATE")) {
				t.Fatal("native fixture lost its private canary")
			}
			for _, remote := range []bool{false, true} {
				raw, err := ProjectCLIRead(got, remote)
				if err != nil || !bytes.Equal(raw, want) {
					t.Fatalf("remote=%t got %s, want %s, error %v", remote, raw, want, err)
				}
			}
		})
	}
}

func TestProjectSanhoSiblingsStatusAndEventReadData(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolSanho, ID: "status", Profile: ProfileSanho, Schemas: []string{sanhoStatusSchema}, Remote: true}
	for _, tc := range []struct {
		name, siblingsStatus, wantStatus string
	}{
		{"healthy", `{"known":true,"reason":null}`, `{"known":true,"reason":null}`},
		{"backup", `{"known":true,"reason":"registry_backup"}`, `{"known":true,"reason":"registry_backup"}`},
		{"unreadable", `{"known":false,"reason":"registry_unreadable"}`, `{"known":false,"reason":"registry_unreadable"}`},
		{"lock_timeout", `{"known":false,"reason":"registry_lock_timeout"}`, `{"known":false,"reason":"registry_lock_timeout"}`},
		{"path_redacted", `{"known":false,"reason":"locked /Users/alice/sanho","extra":"PRIVATE"}`, `{"known":false,"reason":"locked [path redacted]"}`},
		{"email_and_urls_redacted", `{"known":false,"reason":"sync https://secret.invalid/docs.git ssh://host/repo git@github.com:org/repo.git by alice@secret.invalid"}`, `{"known":false,"reason":"sync [url redacted] [url redacted] [url redacted] by [email redacted]"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			native := `{"workspace_id":"/PRIVATE","canonical":{"head":"h","publication_url":"ssh://PRIVATE"},"siblings":[{"actor_email":"PRIVATE@example.com","workspace_id":"/PRIVATE"}],"siblings_status":` + tc.siblingsStatus + `}`
			got := readFixture(t, reg, native, new(0))
			for _, remote := range []bool{false, true} {
				projected, err := EventReadData(got, remote)
				if err != nil {
					t.Fatalf("EventReadData(remote=%t): %v", remote, err)
				}
				raw, err := json.Marshal(projected)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(raw, []byte("PRIVATE")) || bytes.Contains(raw, []byte("actor_email")) || bytes.Contains(raw, []byte("workspace_id")) {
					t.Fatalf("remote=%t leaked private field: %s", remote, raw)
				}
				var doc map[string]json.RawMessage
				if err := json.Unmarshal(raw, &doc); err != nil {
					t.Fatal(err)
				}
				if string(doc["siblings_status"]) != tc.wantStatus {
					t.Fatalf("remote=%t siblings_status = %s, want %s", remote, doc["siblings_status"], tc.wantStatus)
				}
			}
		})
	}
}

func TestProjectGaebokchiPeriodAndResetAt(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolGaebokchi, Profile: ProfileGaebokchi, Schemas: []string{usageSchema}, Remote: true}
	got := readFixture(t, reg, `{"results":[`+
		`{"target_id":"a","provider":"codex","status":"ok","used_percent":37,"period":"weekly","reset_at":"2026-09-26T08:36:14Z"},`+
		`{"target_id":"b","provider":"grok","status":"ok","used_percent":12,"reset_at":"2026-09-27T00:00:00Z"},`+
		`{"target_id":"c","provider":"claude","status":"ok","used_percent":5,"period":"daily","reset_at":null},`+
		`{"target_id":"d","provider":"codex","status":"ok","used_percent":1,"period":"/Users/private","reset_at":"/tmp/private"}`+
		`]}`, new(0))
	for _, remote := range []bool{false, true} {
		raw, err := ProjectCLIRead(got, remote)
		if err != nil {
			t.Fatalf("remote=%t: %v", remote, err)
		}
		var doc struct {
			Results []map[string]any `json:"results"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Results) != 4 {
			t.Fatalf("remote=%t bad results: %s (%v)", remote, raw, err)
		}
		if doc.Results[0]["period"] != "weekly" || doc.Results[0]["reset_at"] != "2026-09-26T08:36:14Z" {
			t.Fatalf("row 0 lost period/reset_at: %+v", doc.Results[0])
		}
		if _, hasPeriod := doc.Results[1]["period"]; hasPeriod || doc.Results[1]["reset_at"] != "2026-09-27T00:00:00Z" {
			t.Fatalf("row 1 should keep reset_at independently of period: %+v", doc.Results[1])
		}
		if doc.Results[2]["period"] != "daily" {
			t.Fatalf("row 2 lost period: %+v", doc.Results[2])
		}
		if _, hasReset := doc.Results[2]["reset_at"]; hasReset {
			t.Fatalf("row 2 kept null reset_at: %+v", doc.Results[2])
		}
		if _, hasPeriod := doc.Results[3]["period"]; hasPeriod {
			t.Fatalf("row 3 leaked path-bearing period: %+v", doc.Results[3])
		}
		if _, hasReset := doc.Results[3]["reset_at"]; hasReset {
			t.Fatalf("row 3 leaked path-bearing reset_at: %+v", doc.Results[3])
		}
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

func TestProjectGaebokchiAccountFiltersPrivateValues(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolGaebokchi, Profile: ProfileGaebokchi, Schemas: []string{usageSchema}, Remote: true}
	for _, tc := range []struct{ account, want string }{
		{"work", "work"},
		{"personal", "personal"},
		{"claude/gpt", "claude/gpt"},
		{"/Users/alice/secret", "[path redacted]"},
		{"work (/tmp/private)", "work ([path redacted])"},
		{"aq:haepari:lock-request:PRIVATE", ""},
		{"work (ghp_PRIVATE)", ""},
		{"sk-proj-PRIVATE123456789", ""},
	} {
		raw, err := json.Marshal(map[string]any{"results": []map[string]string{{
			"target_id": "codex:0", "provider": "codex", "status": "ok", "account": tc.account,
		}}})
		if err != nil {
			t.Fatal(err)
		}
		got := readFixture(t, reg, string(raw), new(0))
		for _, remote := range []bool{false, true} {
			projected, err := ProjectCLIRead(got, remote)
			if err != nil {
				t.Fatal(err)
			}
			var dto struct {
				Results []map[string]string
			}
			if err := json.Unmarshal(projected, &dto); err != nil || len(dto.Results) != 1 {
				t.Fatalf("remote=%t: invalid usage DTO %s (%v)", remote, projected, err)
			}
			if account, present := dto.Results[0]["account"]; account != tc.want || present != (tc.want != "") {
				t.Fatalf("remote=%t account=%q: DTO %s, want account %q", remote, tc.account, projected, tc.want)
			}
		}
	}
}

func TestProjectMulgaeAndPodwayKeepNativePrivateFieldsOnMac(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolMulgae, ID: "status", Profile: ProfileAquarium,
		Schemas: []string{"mulgae.run-status/v1"}, Remote: true}
	got := readFixture(t, reg, `{"schema":"mulgae.run-status/v1","tool_version":"v1","source":{"revision":"r"},
 "data":{"kind":"diagnostic_status_read","run_id":"r_0190f000-0000-7000-8000-00000000000a","run_state":"running","ci_decision":"pass","omitted_count":2,"findings":[{"detail":"PRIVATE finding"}],
 "role_reports":["PRIVATE role"],"excerpt":"PRIVATE excerpt","requirements":[{"content":"PRIVATE requirement"}],
 "reasons":[{"code":"R","message":"PRIVATE reason","future":"PRIVATE"}]}}`, new(0))
	if raw := remoteFixture(t, got); raw != `{"ci_decision":"pass","kind":"diagnostic_status_read","reasons":[{"code":"R"}],"run_id":"r_0190f000-0000-7000-8000-00000000000a","run_state":"running"}` ||
		strings.Count(string(got.LocalData()), "PRIVATE") != 6 {
		t.Fatalf("Mulgae local=%s remote=%s", got.LocalData(), raw)
	}
	// Local browsers get the closed local DTO, not the native document.
	if raw, err := ProjectCLIRead(got, false); err != nil || strings.Count(string(raw), "PRIVATE") != 1 || !strings.Contains(string(raw), "PRIVATE reason") {
		t.Fatalf("Mulgae local DTO = %s, %v", raw, err)
	}
	got = readFixture(t, podwayRead(), podwayResponse, new(0))
	if raw := remoteFixture(t, got); raw != `{"cursor":{"session":"session","session_revision":12},"lifecycle":"running","retained_group_count":3,"schema":"podway.observation-result/v8"}` ||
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
	digest := "sha256:" + strings.Repeat("ab", 32)
	for read, tc := range map[string]struct{ schema, mediaType string }{
		"read-finding": {"mulgae.finding-content/v1", "application/json"},
		"read-report":  {"mulgae.report-content/v1", "text/markdown"},
	} {
		// Even a read registered remote has no remote column.
		reg := ReadRegistration{Tool: domain.ToolMulgae, ID: read, Profile: ProfileAquarium, Schemas: []string{tc.schema}, Remote: true}
		got := readFixture(t, reg, `{"schema":"`+tc.schema+`","tool_version":"v1","source":{"revision":"r"},"data":{"content":"PRIVATE","offset":0,"total_bytes":7,"returned_bytes":7,"next_offset":null,"media_type":"`+tc.mediaType+`","encoding":"utf8","content_sha256":"`+digest+`","reasons":[]}}`, new(0))
		if raw, err := ProjectRemote(got); !errors.Is(err, ErrRemoteProjection) || raw != nil {
			t.Fatalf("rendered private %s output: %s %v", read, raw, err)
		}
		if raw, err := ProjectCLIRead(got, true); !errors.Is(err, ErrRemoteProjection) || raw != nil || HasRemoteProjection(reg) {
			t.Fatalf("remote CLI projection of %s: %s %v", read, raw, err)
		}
	}
	// Reads outside the admitted set never decode.
	for _, read := range []string{"excerpt", "requirements"} {
		reg := ReadRegistration{Tool: domain.ToolMulgae, ID: read, Profile: ProfileAquarium,
			Schemas: []string{"mulgae." + read + "/v1"}, Remote: true}
		body := `{"schema":"mulgae.` + read + `/v1","tool_version":"v1","source":{"revision":"r"},"data":{"content":"PRIVATE"}}`
		if got, err := DecodeRead(reg, ReadInput{Body: []byte(body), ExitCode: new(0)}); !errors.Is(err, ErrIncompatible) || got.LocalData() != nil {
			t.Fatalf("decoded unadmitted %s: %v", read, err)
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
				strings.Contains(remote, "aq:haepari:lock-request:") || strings.Contains(remote, `"kind":"future"`) ||
				strings.Count(remote, `"payload":`) != 2 {
				t.Fatalf("Mac=%s remote=%s", mac, remote)
			}
			for _, want := range []string{`"cursor":3,"job_id":"j","kind":"recovery_intent"`,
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

func TestHaeryongK10DraftProjectionsStripSensitiveFields(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	const id2 = "10000000-0000-0000-0000-000000000002"
	draftRaw := `{"draft_id":"` + id + `","project_id":"` + id2 + `","document_id":"` + id + `","base_version_id":"` + id2 + `","published_version_id":"` + id2 + `","job_id":"` + id2 + `","state":"ready","intent":"draft","revision":2,"etag":"\"draft-2\"","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:01:00Z","candidate_origin":"owner_replacement","title":"Safe /Users/PRIVATE_TITLE","default_page":"index.html","payload_sha256":"` + strings.Repeat("a", 64) + `","failure_reason":"/Volumes/PRIVATE_REASON","generation_link":{"finding_id":"f"}}`
	for _, op := range []string{"get-drafts-id", "post-drafts-id-reject", "post-drafts-id-publish"} {
		reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: op, Profile: ProfileHaeryong, Schemas: []string{HaeryongLibrarySchema}, Remote: true}
		read, err := DecodeRead(reg, ReadInput{HTTPStatus: 200, Body: []byte(`{"data":` + draftRaw + `,"request_id":"k10"}`)})
		if err != nil {
			t.Fatalf("%s decode: %v", op, err)
		}
		out, err := ProjectHaeryongLibrary(read)
		if err != nil {
			t.Fatalf("%s project: %v", op, err)
		}
		text := string(out)
		for _, forbidden := range []string{"PRIVATE", "job_id", "intent", "payload_sha256", "failure_reason", "generation_link"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("%s leaked %q in %s", op, forbidden, text)
			}
		}
		for _, required := range []string{`"draft_id"`, `"candidate_origin":"owner_replacement"`, `"default_page":"index.html"`} {
			if !strings.Contains(text, required) {
				t.Fatalf("%s omitted %s in %s", op, required, text)
			}
		}
		hasPubVer := strings.Contains(text, `"published_version_id":"`+id2+`"`)
		if op == "post-drafts-id-publish" && !hasPubVer {
			t.Fatalf("%s omitted published_version_id in %s", op, text)
		}
		if op != "post-drafts-id-publish" && hasPubVer {
			t.Fatalf("%s unexpectedly exposed published_version_id outside publish: %s", op, text)
		}
	}
	consoleOut, err := ConsoleProject("get-drafts-id-history", id, "", object{
		"next_cursor": nil,
		"items": []any{object{
			"draft_id": id, "revision": json.Number("1"), "state": "ready", "created_at": "2026-12-01T00:00:00Z",
			"candidate_origin": "local_authoring", "title": "Clean draft title", "default_page": "index.html",
			"failure_reason": "/Users/PRIVATE", "job_id": id2,
		}},
	})
	if err != nil || strings.Contains(string(consoleOut), "PRIVATE") || strings.Contains(string(consoleOut), "job_id") ||
		!strings.Contains(string(consoleOut), `"title":"Clean draft title"`) {
		t.Fatalf("draft history console projection: %s (%v)", consoleOut, err)
	}
	jobOut, err := ConsoleProject("get-jobs-id", id, "", object{
		"job_id": id, "kind": "generation", "state": "running", "revision": json.Number("3"),
		"cancel_requested": true, "created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-01T00:00:05Z",
		"reason": "/Users/PRIVATE",
	})
	if err != nil || strings.Contains(string(jobOut), "cancel_requested") || strings.Contains(string(jobOut), "PRIVATE") ||
		!strings.Contains(string(jobOut), `"job_id":"`+id+`"`) {
		t.Fatalf("job console projection failed sensitivity allowlist: %s (%v)", jobOut, err)
	}
}

func TestPodwayRemoteReadAllowlists(t *testing.T) {
	for _, tc := range []struct{ id, schema, fields, keep string }{
		{"status --compact", podwayStatusV1, `"cursor":{"session":"session","attempt":{"node":"step","value":"CANARY","scope":{"kind":"base","root":"CANARY"}}},"items":[{"item":"safe","value":"CANARY"}]`, `"scope":{"kind":"base"}`},
		{PodwayObserveID, podwayObserveV8, `"guidance":{"ready":true,"items":[{"item":"safe","satisfied":false,"value":"CANARY"}],"available_operations":"CANARY"},"goal":{"criteria":[{"id":"safe","actor":"CANARY"}]},"open_blockers":["id",{"value":"CANARY"},"aq%3Apodway%3Apage-token%3APRIVATE"]`, `"open_blockers":["id"]`},
		{"history dag", podwayDAGV1, `"detail":{"scope":{"kind":"base","root":"CANARY"},"definition_digest":"digest","projection_digest":"digest"},"graph":{"nodes":[{"id":"safe","definition":"CANARY"}],"edges":[{"effect":"advance","argv":"CANARY"}],"execution_group":{"anchor":"safe","source":"CANARY"}}`, `"execution_group":{"anchor":"safe"}`},
		{"history attempts", podwayAttemptsV1, `"total":2,"truncated":true,"rows":[{"decision":{"option":"safe","goal_assessment":{"revision":1,"actor":"CANARY"}},"items":[{"item":"safe","location":"CANARY"}]}]`, `"goal_assessment":{"revision":1}`},
		{"history blockers", podwayBlockersV1, `"attempt":{"node":"safe","scope":{"kind":"base","root":"CANARY"}},"rows":[{"blocker_id":"safe","data":"CANARY"}]`, `"blocker_id":"safe"`},
		{"history goal-revisions", podwayGoalsV1, `"rows":[{"closure":{"cause":"goal_revision","source":{"node":"safe","argv":"CANARY"},"feedback":{"text":"safe","working_copy_basis":"CANARY"}}}]`, `"feedback":{"text":"safe"}`},
		{"group list", podwayGroupListV1, `"rows":[{"execution":"safe","working_copy_basis":"CANARY","decision_entries_total":4}]`, `"decision_entries_total":4`},
		{"group show", podwayGroupShowV1, `"total":64,"truncated":true,"group":{"summary":{"execution":"safe","plan":"CANARY"}},"rows":[{"assessment":[{"source":{"node":"safe","actor":"CANARY"},"items":[{"binding":{"item":"safe","location":"CANARY"},"scalar":"CANARY"}]}],"guard_bindings":[{"binding":{"item":"safe","location":"CANARY"}}]}]`, `"truncated":true`},
		{"group prior-work", podwayPriorWorkV1, `"total":13,"truncated":true,"group":{"predecessor":{"execution":"safe","root":"CANARY"}},"rows":[{"source":{"item":{"item":"safe","value":"CANARY"},"attempt":{"node":"safe","root":"CANARY"}}}]`, `"total":13`},
		{"archive list", podwayArchiveListV2, `"count":256,"truncated":true,"oldest":{"archive_slot":1,"root":"CANARY"},"sessions":[{"session_id":"safe","archived_at_ms":9,"actor":"CANARY"}]`, `"count":256`},
		{"archive show", podwayArchiveShowV1, `"archive":{"session_id":"safe","root":"CANARY"},"disposition":{"kind":"not_required","reason":"safe","reference":"CANARY"},"observation":{"schema":"podway.observation-result/v8","items":null,"guidance":{"ready":true,"available_operations":"CANARY"}},"attempt_history":{"attempts":[{"items":[{"item":"safe","value":"CANARY"}]}]}`, `"items":[{"item":"safe"}]`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			result, err := jsonObject([]byte(`{"schema":"` + tc.schema + `","next_page_token":"CANARY",` + tc.fields + `}`))
			if err != nil {
				t.Fatal(err)
			}
			reg := ReadRegistration{Tool: domain.ToolPodway, ID: tc.id, Profile: ProfilePodway, Schemas: []string{tc.schema}, Remote: true}
			envelope := object{"schema": podwaySchema, "generated_at": "now", "result": result,
				"workspace": object{"uuid": "workspace", "latest_workspace_sequence": 1, "root": "/CANARY"}}
			if tc.schema == podwayArchiveListV2 {
				envelope["command"] = "session.archive_list"
			}
			got := readFixture(t, reg, string(rawJSON(envelope)), new(0))
			raw := remoteFixture(t, got)
			if !strings.Contains(raw, tc.keep) || strings.Contains(raw, "CANARY") || strings.Contains(raw, "PRIVATE") {
				t.Fatalf("remote projection: %s", raw)
			}
		})
	}
}

func TestPodwayBrowserProjectionStripsNativeCommandsAndRedactsOnlyDTOText(t *testing.T) {
	const source = `{"schema":"podway.output/v4","workspace":{"uuid":"w","latest_workspace_sequence":1},
		"generated_at":"now","result":{"schema":"podway.observation-result/v8",
		"title":"<b>Read \"/Users/a/file name.md\" then /Volumes/project/run.txt, %2FUsers%2Fencoded%20file.md, and %252FUsers%252Ftwice.md. See https://example.invalid/doc%2Fpage.</b>",
		"cursor":{"session":"aq%3Apodway%3Aplan-token%3APRIVATE","attempt":{"node":"safe","aq:podway:token:PRIVATE":"safe"}},
		"guidance":{"ready":true,"available_operations":[{"argv":["secret"]}]},
		"lifecycle_guidance":{"activity":"current","current_terminal_disposition":true,
			"operations":[{"command":"session.reset","requires_explicit_authorization":true}]},
		"mutation_templates":[{"argv":["secret"]}],"nested":{"allowed_actions":["secret"],"recovery":{"argv":["secret"]}}}}`
	read := readFixture(t, podwayRead(), source, new(0))
	native := read.LocalData()
	const want = `\u003cb\u003eRead \"[path redacted]\" then [path redacted], [path redacted], and [path redacted]. See https://example.invalid/doc%2Fpage.\u003c/b\u003e`
	for _, remote := range []bool{false, true} {
		browser, err := ProjectCLIRead(read, remote)
		events, eventErr := EventReadData(read, remote)
		for _, raw := range []string{string(browser), string(rawJSON(events))} {
			if err != nil || eventErr != nil || !strings.Contains(raw, want) || !strings.Contains(raw, `"ready":true`) ||
				strings.Contains(raw, "PRIVATE") || strings.Contains(raw, "secret") || strings.Contains(raw, "session.reset") ||
				strings.Contains(raw, `"operations"`) {
				t.Fatalf("remote=%t browser=%s err=%v event err=%v", remote, raw, err, eventErr)
			}
			if !remote && !strings.Contains(raw, `"activity":"current"`) {
				t.Fatalf("local browser dropped lifecycle metadata: %s", raw)
			}
		}
	}
	if !bytes.Equal(read.LocalData(), native) || !bytes.Contains(native, []byte("session.reset")) {
		t.Fatal("browser projection mutated Mac-native data")
	}
	itemRegistration := ReadRegistration{Tool: domain.ToolPodway, ID: "history item", Profile: ProfilePodway,
		Schemas: []string{podwayItemV1}, Remote: true, RemoteFields: []string{"data"}}
	item := readFixture(t, itemRegistration, `{"schema":"podway.output/v4","generated_at":"now",
		"workspace":{"uuid":"w","latest_workspace_sequence":1},
		"result":{"schema":"podway.successor-history-item-result/v1","data":"local item"}}`, new(0))
	if raw, err := ProjectCLIRead(item, false); err != nil || !bytes.Contains(raw, []byte("local item")) {
		t.Fatalf("local history item: %s, %v", raw, err)
	}
	if raw, err := ProjectCLIRead(item, true); !errors.Is(err, ErrRemoteProjection) || raw != nil {
		t.Fatalf("remote history item: %s, %v", raw, err)
	}
}

func TestRedactDisplayPathsAfterStackAndANSIPrefixes(t *testing.T) {
	const path = "/Users/alice/project/test.js:17"
	for _, tc := range []struct{ name, input, want string }{
		{"stack frame", "test@" + path, "test@[path redacted]"},
		{"ANSI color", "test\x1b[1;31m" + path + "\x1b[0m", "test\x1b[1;31m[path redacted]\x1b[0m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := redactDisplayPaths(tc.input); got != tc.want {
				t.Fatalf("redacted path = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRedactDisplayPathsAttachedToCompilerFlags(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"clang -I/Users/operator/private/include", "clang -I[path redacted]"},
		{"-L/Users/operator/private/lib", "-L[path redacted]"},
		{"clang '-F/Users/operator/private/frameworks'", "clang '-F[path redacted]'"},
		{`clang "-I/Users/operator/Private Project/include"`, `clang "-I[path redacted]"`},
		{"pkg/sub/file.go a-b/c -Ipkg/sub", "pkg/sub/file.go a-b/c -Ipkg/sub"},
		{"http://example.test/-I/path https://example.test/pkg/sub", "http://example.test/-I/path https://example.test/pkg/sub"},
		{"https://example.test/?q=-I/include", "https://example.test/?q=-I/include"},
		{"https://example.test/docs/(-I/path)", "https://example.test/docs/(-I/path)"},
	} {
		if got := redactDisplayPaths(tc.input); got != tc.want {
			t.Errorf("redactDisplayPaths(%q) = %q, want %q", tc.input, got, tc.want)
		}
		if got := ContainsAbsolutePath(tc.input); got != (tc.input != tc.want) {
			t.Errorf("ContainsAbsolutePath(%q) = %v", tc.input, got)
		}
	}
}

func TestHaeryongJobContextRefsFilterPrivateAndAllowValid(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	const id2 = "10000000-0000-0000-0000-000000000002"
	mixedRefs := []any{
		"aq:haeryong:draft:" + id,
		"aq:haepari:lock-request:SECRET",
		"aq:haepari:grant:SECRET",
		"/Users/SECRET",
		"aq:haeryong:draft:" + id,
	}
	assertJobOut := func(label string, out []byte) {
		t.Helper()
		text := string(out)
		wantRefs := `"context_refs":["aq:haeryong:draft:` + id + `"]`
		if !strings.Contains(text, wantRefs) {
			t.Fatalf("%s omitted expected deduplicated context_refs %s in %s", label, wantRefs, text)
		}
		for _, forbidden := range []string{"aq:haepari", "lock-request", "grant", "SECRET"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("%s leaked private ref token %q in %s", label, forbidden, text)
			}
		}
	}

	rawJob, err := json.Marshal(object{
		"job_id": id, "kind": "generation", "state": "running", "revision": 3,
		"created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-01T00:00:05Z",
		"context_refs": mixedRefs,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawList, err := json.Marshal(object{"next_cursor": nil, "items": []any{json.RawMessage(rawJob)}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		op   string
		body []byte
	}{
		{"get-jobs-id", []byte(`{"data":` + string(rawJob) + `,"request_id":"k10"}`)},
		{"get-jobs", []byte(`{"data":` + string(rawList) + `,"request_id":"k10"}`)},
	} {
		reg := ReadRegistration{Tool: domain.ToolHaeryong, ID: tc.op, Profile: ProfileHaeryong, Schemas: []string{HaeryongLibrarySchema}, Remote: true}
		decoded, err := DecodeRead(reg, ReadInput{HTTPStatus: 200, Body: tc.body})
		if err != nil {
			t.Fatalf("ProjectHaeryongLibrary decode %s: %v", tc.op, err)
		}
		out, err := ProjectHaeryongLibrary(decoded)
		if err != nil {
			t.Fatalf("ProjectHaeryongLibrary %s: %v", tc.op, err)
		}
		assertJobOut("invoke/"+tc.op, out)
	}

	jobDoc := object{
		"job_id": id, "kind": "generation", "state": "running", "revision": json.Number("3"),
		"created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-01T00:00:05Z",
		"context_refs": mixedRefs,
	}
	for _, tc := range []struct {
		op  string
		doc object
	}{
		{"get-jobs-id", jobDoc},
		{"post-jobs-id-cancel", jobDoc},
		{"get-jobs", object{"next_cursor": nil, "items": []any{jobDoc}, "context_ref": id2}},
	} {
		out, err := ConsoleProject(tc.op, id, "", tc.doc)
		if err != nil {
			t.Fatalf("ConsoleProject %s: %v", tc.op, err)
		}
		assertJobOut("console/"+tc.op, out)
	}
}
