package server

import (
	"strings"
	"testing"

	"github.com/boombuler/barcode/qr"
	"github.com/mtsonline/tickytally/internal/lists"
)

func TestListURLAndQR(t *testing.T) {
	s := &Server{Lists: &lists.Service{BaseURL: "https://tt.example.com/"}}
	u := s.listURL("Ab-9_x")
	if u != "https://tt.example.com/#/l/Ab-9_x" {
		t.Fatalf("url %q", u)
	}
	code, err := qr.Encode(u, qr.M, qr.Auto)
	if err != nil || code.Content() != u {
		t.Fatalf("encode: %v %q", err, code.Content())
	}
	svg, err := qrSVG(u)
	if err != nil {
		t.Fatal(err)
	}
	n := code.Bounds().Dx()
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if r, _, _, _ := code.At(x, y).RGBA(); r < 0x8000 {
				dark++
			}
		}
	}
	if got := strings.Count(svg, "h1v1h-1z"); got != dark || dark == 0 {
		t.Fatalf("modules %d, want %d", got, dark)
	}
	if !strings.Contains(svg, `viewBox="0 0 `) || !strings.Contains(svg, "M4 4h1v1h-1z") { // finder pattern corner after quiet zone
		t.Fatalf("svg: %.200s", svg)
	}
}
