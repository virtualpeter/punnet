package auth

import (
	"testing"
	"time"
)

func TestMintAndParse(t *testing.T) {
	svc, err := NewService("0123456789abcdef0123456789abcdef", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := svc.Mint("admin", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := svc.Parse(tok)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Username != "admin" || claims.Role != RoleAdmin {
		t.Fatalf("%+v", claims)
	}
}

func TestPasswordHash(t *testing.T) {
	hash, err := HashPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(hash, "secret") || CheckPassword(hash, "nope") {
		t.Fatal("password check failed")
	}
}

func TestLoadOrCreateSigningKey(t *testing.T) {
	home := t.TempDir()
	first, err := LoadOrCreateSigningKey(home)
	if err != nil {
		t.Fatal(err)
	}
	second, err := LoadOrCreateSigningKey(home)
	if err != nil {
		t.Fatal(err)
	}
	if first == "" || first != second {
		t.Fatalf("key %q vs %q", first, second)
	}
}
