package host

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

func TestClearHaepariCarriersBeforeChildren(t *testing.T) {
	for _, name := range domain.HaepariCarrierEnvironment {
		t.Setenv(name, "inherited-"+name)
	}
	ClearHaepariCarriers()
	for _, name := range domain.HaepariCarrierEnvironment {
		if _, present := os.LookupEnv(name); present {
			t.Fatalf("%s survived the startup clear", name)
		}
	}
	out, err := exec.Command("/usr/bin/env").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range domain.HaepariCarrierEnvironment {
		if strings.Contains(string(out), name+"=") {
			t.Fatalf("child inherited %s", name)
		}
	}
}
