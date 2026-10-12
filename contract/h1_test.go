package contract_test

import (
	"encoding/json"
	"os"
	"testing"

	client "github.com/rootkernel/gul/contract/generated/go/clientv2"
	_ "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

func TestH1TypedWireFixturesAndMethodCoverage(t *testing.T) {
	data, err := os.ReadFile("h1/source/docs/protocol/dolgorae-gul-consumer-v2.fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	type item struct {
		ID      string          `json:"id"`
		Message string          `json:"grpc_message"`
		JSON    json.RawMessage `json:"grpc_json"`
	}
	var fixtures struct {
		Positive []item                                               `json:"positive"`
		Negative []item                                               `json:"negative"`
		Methods  map[string]struct{ Request, Response, Error string } `json:"method_cases"`
	}
	if err = json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, row := range fixtures.Positive {
		t.Run(row.ID, func(t *testing.T) {
			typ, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(row.Message))
			if err != nil {
				t.Fatal(err)
			}
			message := typ.New().Interface()
			if err = client.Decode(row.JSON, message); err != nil {
				t.Fatal(err)
			}
			wire, err := proto.Marshal(message)
			if err != nil {
				t.Fatal(err)
			}
			decoded := typ.New().Interface()
			if err = proto.Unmarshal(wire, decoded); err != nil || !proto.Equal(message, decoded) {
				t.Fatal("wire round trip", err)
			}
		})
		seen[row.ID] = true
	}
	if len(fixtures.Methods) != 28 {
		t.Fatal("new method coverage changed")
	}
	for method, row := range fixtures.Methods {
		if !seen[row.Request] || !seen[row.Response] || !seen[row.Error] {
			t.Fatalf("missing typed request/response/error: %s", method)
		}
	}
	for _, row := range fixtures.Negative {
		t.Run(row.ID, func(t *testing.T) {
			typ, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(row.Message))
			if err != nil {
				t.Fatal(err)
			}
			if err = client.Decode(row.JSON, typ.New().Interface()); err == nil {
				t.Fatal("accepted negative wire fixture")
			}
		})
	}
}
