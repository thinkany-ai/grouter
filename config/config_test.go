package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAdminTokenEnvironmentOverride(t *testing.T) {
	old := C
	t.Cleanup(func() { C = old })
	path := filepath.Join(t.TempDir(), "env.toml")
	if err := os.WriteFile(path, []byte("[admin]\nkey = 'login-password'\ntoken = 'file-token'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"environment-token", ""} {
		t.Setenv("GROUTER_ADMIN_TOKEN", value)
		if err := Load(path); err != nil {
			t.Fatal(err)
		}
		if C.Admin.Token != value || C.Admin.Key != "login-password" {
			t.Fatal("token override affected password or failed to disable API")
		}
	}
}
