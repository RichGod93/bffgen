package utils

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCheckToolGo(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	info := CheckTool("Go", "go")
	if !info.Installed || !strings.HasPrefix(info.Version, "go version") {
		t.Fatalf("CheckTool(go) = installed %v, version %q; want installed, \"go version …\"", info.Installed, info.Version)
	}
}
