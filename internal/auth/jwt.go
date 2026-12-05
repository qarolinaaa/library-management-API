package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Claims struct {
	UserID  int64  `json:"sub"`
	Role    string `json:"role"`
	Expires int64  `json:"exp"`
}

func Sign(c Claims, secret []byte) (string, error) {
	h, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	p, e := json.Marshal(c)
	if e != nil {
		return "", e
	}
	a := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(a))
	return a + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)), nil
}
func Parse(token string, secret []byte) (Claims, error) {
	var c Claims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c, errors.New("invalid token")
	}
	a := parts[0] + "." + parts[1]
	sig, e := base64.RawURLEncoding.DecodeString(parts[2])
	if e != nil {
		return c, e
	}
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(a))
	if !hmac.Equal(sig, m.Sum(nil)) {
		return c, errors.New("invalid signature")
	}
	p, e := base64.RawURLEncoding.DecodeString(parts[1])
	if e != nil {
		return c, e
	}
	if e = json.Unmarshal(p, &c); e != nil {
		return c, e
	}
	if c.UserID <= 0 || c.Expires <= time.Now().Unix() {
		return c, fmt.Errorf("expired or invalid claims")
	}
	if c.Role != "USER" && c.Role != "ADMIN" {
		return c, errors.New("invalid role")
	}
	return c, nil
}
