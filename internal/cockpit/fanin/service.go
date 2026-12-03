package fanin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

type ServiceRead struct {
	Operation string
	DTO       contracts.ReadRegistration
}

type ServiceBinding struct {
	InvalidationOnly bool
	Snapshot         ServiceRead
	Event            contracts.ReadRegistration
	Baseline         string // Empty only when a baseline probe is registered.
	ResumeQuery      string // Pinned NDJSON cursor field, if supported.
}

func eligibleRead(client *serviceclient.Client, id string) bool {
	op, found := client.Operation(id)
	return found && op.Class == "read" && !op.Blocking && op.Response != "stream"
}

// BindService adds transport functions to a reviewed source. No browser
// parameters or headers are forwarded through these background calls.
func BindService(source Source, client *serviceclient.Client, index int, input serviceclient.Request, binding ServiceBinding) (Source, error) {
	declarations := client.Events()
	if index < 0 || index >= len(declarations) {
		return Source{}, serviceclient.ErrOperation
	}
	decl := declarations[index]
	source.Mode = decl.Mode
	source.InvalidationOnly = binding.InvalidationOnly
	if input.Body != nil || binding.Snapshot.Operation != "" && !eligibleRead(client, binding.Snapshot.Operation) ||
		source.Mode != "poll" && binding.Snapshot.Operation == "" ||
		binding.Baseline != "" && !eligibleRead(client, binding.Baseline) {
		return Source{}, contracts.ErrIncompatible
	}
	header := http.Header{}
	header.Set("Aquarium-Client", "gul/0.2.0")
	header.Set("Aquarium-Actor-Via", "gul")
	header.Set("Aquarium-Passive-Read", "1")
	input.Header, input.TrustedHeader = nil, header
	input.Params, input.Query = maps.Clone(input.Params), cloneQuery(input.Query)
	request := func(operation string) serviceclient.Request {
		copy := input
		if op, ok := client.Operation(operation); ok && op.Method != http.MethodGet && op.Method != http.MethodHead {
			copy.TrustedHeader = header.Clone()
			copy.TrustedHeader.Del("Aquarium-Passive-Read")
		}
		return copy
	}
	eventInput := request(decl.Operation)

	source.Read = func(ctx context.Context, marker string) (Observation, error) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var response *serviceclient.Response
		var err error
		dto := binding.Snapshot.DTO
		if source.Mode == "poll" {
			response, err = client.Poll(ctx, index, eventInput, marker)
			dto = binding.Event
		} else {
			response, err = client.Do(ctx, binding.Snapshot.Operation, request(binding.Snapshot.Operation))
		}
		if err != nil {
			return Observation{}, err
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(response.Body, serviceclient.MaxEventFrameBytes+1))
		if err != nil {
			return Observation{}, err
		}
		if len(raw) > serviceclient.MaxEventFrameBytes {
			return Observation{}, contracts.ErrIncompatible
		}
		if binding.InvalidationOnly {
			if _, err := observe(raw, dto, response.StatusCode, decl.Marker, false); err != nil {
				return Observation{}, err
			}
			return Observation{Native: []byte("{}")}, nil
		}
		return observe(raw, dto, response.StatusCode, decl.Marker, source.Mode == "wait")
	}
	switch decl.Mode {
	case "wait":
		if binding.Baseline == "" && !client.HasWaitProbe(index) {
			return Source{}, contracts.ErrIncompatible
		}
		source.Baseline = func(ctx context.Context) (serviceclient.ChangeMarker, error) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if binding.Baseline == "" {
				return client.ProbeWait(ctx, index, eventInput)
			}
			response, err := client.Do(ctx, binding.Baseline, request(binding.Baseline))
			if err != nil {
				return serviceclient.ChangeMarker{}, err
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK {
				return serviceclient.ChangeMarker{}, serviceclient.ErrUnavailable
			}
			return serviceclient.ReadChangeMarker(response.Body)
		}
		timeout := min(25*time.Second, client.WaitTimeoutCap(index))
		source.Wait = func(ctx context.Context, after serviceclient.ChangeMarker) (serviceclient.ChangeMarker, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout+3*time.Second)
			defer cancel()
			result, err := client.WaitWithRequest(ctx, index, eventInput, after, timeout)
			return result.ChangeMarker, err
		}
	case "sse":
		source.Open = func(ctx context.Context, resume string, opened func() error, emit func(Observation)) (string, error) {
			if err := client.VerifyBinding(); err != nil {
				return "", err
			}
			stream, err := client.OpenSSE(ctx, index, eventInput, resume)
			if err != nil {
				return resume, err
			}
			defer stream.Close()
			if err := opened(); err != nil {
				return resume, err
			}
			for {
				event, err := stream.Next()
				if err != nil {
					return resume, err
				}
				if event.Resync {
					if binding.InvalidationOnly {
						marker, err := serviceclient.HaeryongResyncCursor(event)
						if err != nil {
							return "", err
						}
						return marker, ErrResync
					}
					return "", ErrResync
				}
				if event.Data != "" && event.Type != "heartbeat" {
					if binding.InvalidationOnly {
						emit(Observation{Native: []byte("{}"), Marker: event.ID, LibraryPolicyChanged: haeryongPolicyEvent(event)})
						resume = event.ID
						continue
					}
					value, err := observe([]byte(event.Data), binding.Event, 200, decl.Marker, false)
					if err != nil {
						return "", err
					}
					if value.Marker == "" && event.HasID {
						value.Marker = event.ID
					}
					emit(value)
				}
				resume = event.ID
			}
		}
	case "ndjson":
		source.Open = func(ctx context.Context, resume string, opened func() error, emit func(Observation)) (string, error) {
			req := eventInput
			if binding.ResumeQuery != "" {
				req.Query = cloneQuery(input.Query)
				if resume != "" {
					req.Query.Set(binding.ResumeQuery, resume)
				}
			}
			stream, err := client.OpenNDJSON(ctx, index, req)
			if err != nil {
				return resume, err
			}
			defer stream.Close()
			if err := opened(); err != nil {
				return resume, err
			}
			for {
				record, err := stream.Next()
				if err != nil {
					return resume, err
				}
				switch record.Type {
				case serviceclient.NDJSONResync:
					return "", ErrResync
				case serviceclient.NDJSONEnd:
					return resume, nil
				case serviceclient.NDJSONError:
					return resume, serviceclient.ErrUnavailable
				case serviceclient.NDJSONPage:
					value, err := observe(record.Raw, binding.Event, 200, decl.Marker, false)
					if err != nil {
						return "", err
					}
					if err := observationResync(value); err != nil {
						return "", err
					}
					emit(value)
					if binding.ResumeQuery != "" && value.Marker != "" {
						resume = value.Marker
					}
				}
			}
		}
	}
	return source, nil
}

func haeryongPolicyEvent(event serviceclient.SSEEvent) bool {
	switch event.Type {
	case "policy.changed", "document.lifecycle_changed":
		return true
	case "resource.invalidated":
		data, err := contracts.RequestObject([]byte(event.Data))
		resource, _ := data["resource"].(map[string]any)
		return err == nil && (data["resource_type"] == "renderer_origin_binding" || resource["type"] == "renderer_origin_binding")
	default:
		return false
	}
}

func cloneQuery(query url.Values) url.Values {
	copy := make(url.Values, len(query))
	for key, v := range query {
		copy[key] = append([]string(nil), v...)
	}
	return copy
}

func observe(raw []byte, reg contracts.ReadRegistration, status int, marker string, pair bool) (Observation, error) {
	value := Observation{Native: raw}
	if status == http.StatusNotModified {
		return Observation{}, nil
	}
	doc, err := contracts.RequestObject(raw)
	if err != nil {
		if status >= 400 {
			return Observation{}, serviceclient.ErrUnavailable
		}
		return Observation{}, contracts.ErrIncompatible
	}
	if len(reg.Schemas) != 0 {
		read, err := contracts.DecodeRead(reg, contracts.ReadInput{Body: raw, HTTPStatus: status})
		if err != nil {
			return Observation{}, err
		}
		value, err = FromRead(read)
		if err != nil {
			return Observation{}, err
		}
		value.Native = raw
	} else if status < 200 || status >= 300 {
		return Observation{}, serviceclient.ErrUnavailable
	}
	if value.Marker == "" {
		value.Marker = changeField(doc, marker)
	}
	if pair {
		value.Pair, err = snapshotPair(raw)
		if err != nil {
			return Observation{}, err
		}
	}
	return value, nil
}

// FromRead retains the verified DTO registration and its native revision.
// Producer errors supply only the stable code to the cadence policy.
func FromRead(read contracts.ReadResult) (Observation, error) {
	if failure, failed := read.Failure(); failed {
		return Observation{}, pollFailure(failure.Code)
	}
	data, err := contracts.EventReadData(read, false)
	if err != nil {
		return Observation{}, err
	}
	meta := read.Metadata()
	marker := meta.Revision
	if marker == "" {
		marker = changeField(data, "")
	}
	if marker == "" && meta.Sequence != nil {
		marker = strconv.FormatUint(*meta.Sequence, 10)
	}
	if marker == "" && len(meta.NextCursor) > 0 {
		marker = cursorValue(meta.NextCursor)
	}
	return Observation{Read: &read, Marker: marker}, nil
}

func cursorValue(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	return string(raw)
}

func changeField(doc map[string]any, marker string) string {
	for _, key := range []string{marker, "revision", "cursor", "current_cursor", "event_cursor", "job_revision", "next_cursor"} {
		if key == "" {
			continue
		}
		switch value := doc[key].(type) {
		case string:
			if value != "" {
				return value
			}
		case json.Number:
			return string(value)
		}
	}
	for _, key := range []string{"data", "source", "events", "snapshot"} {
		if child, ok := doc[key].(map[string]any); ok {
			if value := changeField(child, marker); value != "" {
				return value
			}
		}
	}
	return ""
}

func snapshotPair(raw []byte) (*serviceclient.ChangeMarker, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, contracts.ErrIncompatible
	}
	if pair, ok := doc["change_marker"]; ok {
		marker, err := serviceclient.DecodeChangeMarker(pair)
		return &marker, err
	}
	if doc["epoch"] != nil || doc["generation"] != nil {
		pair := fmt.Appendf(nil, `{"epoch":%s,"generation":%s}`, doc["epoch"], doc["generation"])
		marker, err := serviceclient.DecodeChangeMarker(pair)
		return &marker, err
	}
	for _, key := range []string{"data", "source", "snapshot"} {
		if child := doc[key]; len(child) > 0 && child[0] == '{' {
			if marker, err := snapshotPair(child); marker != nil || err != nil {
				return marker, err
			}
		}
	}
	return nil, nil
}

func observationResync(value Observation) error {
	if value.Read != nil {
		data, _ := contracts.EventReadData(*value.Read, false)
		if _, ok := data["resync"].(map[string]any); ok {
			return ErrResync
		}
	}
	return nil
}
