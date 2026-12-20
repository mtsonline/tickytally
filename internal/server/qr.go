package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/boombuler/barcode/qr"
	"github.com/mtsonline/tickytally/internal/apperr"
)

// listURL is the public address of a list (what the QR code holds), the
// same link as in the reminder mails.
func (s *Server) listURL(id string) string {
	return strings.TrimSuffix(s.Lists.BaseURL, "/") + "/#/l/" + id
}

// listQR returns the QR code of a list as SVG, for those who manage it.
func (s *Server) listQR(w http.ResponseWriter, r *http.Request) error {
	l, err := s.Lists.Get(r.Context(), principal(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	if !l.CanManage {
		return apperr.Forbidden("err.forbidden")
	}
	url := s.listURL(l.PublicID)
	if l.Invite != "" { // with the invitation link, people without account can register
		url = strings.TrimSuffix(s.Lists.BaseURL, "/") + "/#/join/" + l.PublicID + "/" + l.Invite
	}
	svg, err := qrSVG(url)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "private, no-store")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="tickytally-qr.svg"`)
	}
	_, err = w.Write([]byte(svg)) // #nosec G705 -- generated QR code: only rectangles, no text from the request
	return err
}

// qrSVG draws the QR code (error correction M) as one SVG path with a
// quiet zone of 4 modules, black on white, so it prints and scans well.
func qrSVG(content string) (string, error) {
	code, err := qr.Encode(content, qr.M, qr.Auto)
	if err != nil {
		return "", err
	}
	n := code.Bounds().Dx()
	const quiet = 4
	var p strings.Builder
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if r, _, _, _ := code.At(x, y).RGBA(); r < 0x8000 {
				fmt.Fprintf(&p, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	size := n + 2*quiet
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img"><title>QR</title><rect width="100%%" height="100%%" fill="#fff"/><path fill="#000" d="%s"/></svg>`, size, size, p.String()), nil
}
