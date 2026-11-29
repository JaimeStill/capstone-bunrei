package client_test

import (
	"os"
	"strings"
	"testing"
)

const root = "github.com/JaimeStill/capstone-bunrei"

func TestModule_RequiresNoServicePackage(t *testing.T) {
	mod, err := os.ReadFile("../go.mod")
	if err != nil {
		t.Fatalf("read client/go.mod: %v", err)
	}

	block := false
	for i, raw := range strings.Split(string(mod), "\n") {
		line := i + 1
		text, _, _ := strings.Cut(raw, "//")
		fields := strings.Fields(text)
		switch {
		case len(fields) == 0:
			continue
		case block && fields[0] == ")":
			block = false
			continue
		case fields[0] == "require" && len(fields) > 1 && fields[1] == "(":
			block = true
			continue
		case fields[0] == "require":
			fields = fields[1:]
		case !block:
			continue
		}
		if len(fields) > 0 && fields[0] == root {
			t.Errorf("client/go.mod:%d requires %s: the client module imports no package of the service; move what it needs into client, or drop the requirement", line, root)
		}
	}
}
