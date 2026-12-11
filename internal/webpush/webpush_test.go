package webpush

import (
	"crypto/ecdh"
	"strings"
	"testing"
	"time"
)

// TestEncryptRFC8291 checks Encrypt against RFC 8291 Appendix A.
func TestEncryptRFC8291(t *testing.T) {
	d := func(s string) []byte {
		b, err := decode(strings.ReplaceAll(s, " ", ""))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	as, err := ecdh.P256().NewPrivateKey(d("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Encrypt(d("V2hlbiBJIGdyb3cgdXAsIEkgd2FudCB0byBiZSBhIHdhdGVybWVsb24"),
		"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		"BTBZMqHH6r4Tts7J_aSIgg", as, d("DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8" +
		"8pfeW0KbunFT06SuDKoJH9Ql87S1QUrdirN6GcG7sFz1y1sqLgVi1VhjVkHsUoEsbI_0LpXMuGvnzQ"
	header, ct := d(want[:115]), d(want[115:])
	if string(got[:86]) != string(header) || string(got[86:]) != string(ct) {
		t.Fatalf("got %s", b64.EncodeToString(got))
	}
}

func TestKeyAndJWT(t *testing.T) {
	k, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	v, err := ParseKey(k)
	if err != nil || len(v.Public) != 87 { // 65 bytes base64url
		t.Fatalf("ParseKey: %v, public %q", err, v.Public)
	}
	tok, err := v.jwt("https://fcm.googleapis.com", "https://lmalfoid.com", time.Unix(100, 0))
	if err != nil || strings.Count(tok, ".") != 2 {
		t.Fatalf("jwt %q, %v", tok, err)
	}
}

func TestAllowed(t *testing.T) {
	for ep, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":              true,
		"https://updates.push.services.mozilla.com/wpush/v2/x": true,
		"https://web.push.apple.com/QX":                        true,
		"https://wns2-par02p.notify.windows.com/w/?token=x":    true,
		"http://fcm.googleapis.com/fcm/send/abc":               false,
		"https://fcm.googleapis.com.evil.example/x":            false,
		"https://evilpush.apple.com.example/x":                 false,
		"https://fcm.googleapis.com:8443/x":                    false,
		"https://user@fcm.googleapis.com/x":                    false,
		"https://127.0.0.1/x":                                  false,
	} {
		if Allowed(ep) != want {
			t.Errorf("Allowed(%q) = %v", ep, !want)
		}
	}
}
