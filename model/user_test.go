package model

import "testing"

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
