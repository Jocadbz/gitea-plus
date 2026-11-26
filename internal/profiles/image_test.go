package profiles

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestBannerSanitize(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	b.WriteString("untrusted trailing content")
	got, err := SanitizeBanner(&b)
	if err != nil || got.MIME != "image/png" || got.Width != 2 || got.Height != 3 {
		t.Fatalf("valid PNG rejected: %+v %v", got, err)
	}
	if bytes.Contains(got.Data, []byte("untrusted trailing content")) {
		t.Fatal("trailing content retained")
	}
	if _, err := SanitizeBanner(strings.NewReader("<svg></svg>")); err == nil {
		t.Fatal("SVG accepted")
	}
	if _, err := SanitizeBanner(strings.NewReader(strings.Repeat("x", MaxImageBytes+1))); err == nil {
		t.Fatal("oversized input accepted")
	}
}

func TestAccent(t *testing.T) {
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{"#123abc", true}, {"#ABCDEF", true}, {"#fff", false},
		{"#123456; color:red", false}, {"red", false}, {"", false},
	} {
		if got := ValidAccent(tc.value); got != tc.valid {
			t.Errorf("%q: got %v", tc.value, got)
		}
	}
}
