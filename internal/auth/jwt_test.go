package auth

import (
	"testing"
	"time"
)

func TestSignAndParse(t *testing.T) {
	secret := []byte("01234567890123456789012345678901")
	token, e := Sign(Claims{UserID: 7, Role: "USER", Expires: time.Now().Add(time.Hour).Unix()}, secret)
	if e != nil {
		t.Fatal(e)
	}
	c, e := Parse(token, secret)
	if e != nil || c.UserID != 7 || c.Role != "USER" {
		t.Fatalf("claims=%+v err=%v", c, e)
	}
}
func TestRejectExpiredToken(t *testing.T) {
	token, _ := Sign(Claims{UserID: 1, Role: "ADMIN", Expires: time.Now().Add(-time.Minute).Unix()}, []byte("01234567890123456789012345678901"))
	if _, e := Parse(token, []byte("01234567890123456789012345678901")); e == nil {
		t.Fatal("expected expired token error")
	}
}
func TestRejectTamperedToken(t *testing.T) {
	secret := []byte("01234567890123456789012345678901")
	token, _ := Sign(Claims{UserID: 1, Role: "USER", Expires: time.Now().Add(time.Hour).Unix()}, secret)
	if _, e := Parse(token+"x", secret); e == nil {
		t.Fatal("expected signature error")
	}
}
