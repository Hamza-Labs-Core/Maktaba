package ca

import (
	"regexp"
	"testing"
)

// The value the Android (HomeTrustTest) and Apple (HomeTrustTests) apps hold too: the code
// of the bytes "maktaba" taken as a certificate's DER.
func TestHomeCode(t *testing.T) {
	if got, want := Code([]byte("maktaba")), "22HB-YLOG-GPXP-PURU"; got != want {
		t.Fatalf("Code = %s, want %s", got, want)
	}
}

func TestHomeCodeIsBase32OfTheCASHA256(t *testing.T) {
	c, err := New("home")
	if err != nil {
		t.Fatal(err)
	}
	code := c.Code()
	if !regexp.MustCompile(`^[A-Z2-7]{4}(-[A-Z2-7]{4}){3}$`).MatchString(code) {
		t.Fatalf("code %q is not four groups of base32", code)
	}
	if code != Code(c.Cert.Raw) {
		t.Fatal("the CA's code is not the code of its DER")
	}
	other, _ := New("home")
	if other.Code() == code {
		t.Fatal("two CAs share a code")
	}
}
