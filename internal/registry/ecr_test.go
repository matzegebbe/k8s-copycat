package registry

import (
	"encoding/base64"
	"testing"
)

func TestDecodeECRToken(t *testing.T) {
	encode := func(value string) *string {
		return new(base64.StdEncoding.EncodeToString([]byte(value)))
	}
	for name, token := range map[string]*string{
		"missing token":     nil,
		"invalid base64":    new("!"),
		"missing separator": encode("AWS"),
		"empty password":    encode("AWS:"),
		"empty user":        encode(":pass"),
	} {
		if _, _, err := decodeECRToken(token); err == nil {
			t.Errorf("accepted malformed token with %s", name)
		}
	}
	user, password, err := decodeECRToken(encode("AWS:pass:word"))
	if err != nil || user != "AWS" || password != "pass:word" {
		t.Fatalf("unexpected credentials or error: %q, %q, %v", user, password, err)
	}
}
