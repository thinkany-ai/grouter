package model

import (
	"testing"

	"github.com/grouter/grouter/config"
)

func TestPasswordHash(t *testing.T) {
	hash, err := hashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if hash == "correct horse battery staple" {
		t.Fatal("password was not hashed")
	}
}

func TestNormalizeUsername(t *testing.T) {
	if got := normalizeUsername("  Acme.Team  "); got != "acme.team" {
		t.Fatalf("normalizeUsername() = %q", got)
	}
}

func TestConfiguredAdminUsername(t *testing.T) {
	previous := config.C.Admin.Username
	t.Cleanup(func() { config.C.Admin.Username = previous })

	config.C.Admin.Username = " Admin@GRouter.AI "
	if got := configuredAdminUsername(); got != "admin@grouter.ai" {
		t.Fatalf("configuredAdminUsername() = %q", got)
	}

	config.C.Admin.Username = ""
	if got := configuredAdminUsername(); got != "admin" {
		t.Fatalf("configuredAdminUsername() fallback = %q", got)
	}
}
