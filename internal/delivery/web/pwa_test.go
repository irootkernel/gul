package web

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPWAInstalledMetadataIconsAndWorkerAsset(t *testing.T) {
	request := httptest.NewRequest("GET", "https://gul.example/manifest.webmanifest", nil)
	response := httptest.NewRecorder()
	BrowserHandler().ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatal(response.Code)
	}
	var manifest struct {
		Lang, ID, StartURL, Scope string
		Icons                     []struct{ Src, Sizes, Purpose string }
		Shortcuts                 []struct{ URL string }
	}
	// Explicit wire fields exercise the delivered JSON, independent of Go names.
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(wire["lang"], &manifest.Lang)
	json.Unmarshal(wire["id"], &manifest.ID)
	json.Unmarshal(wire["start_url"], &manifest.StartURL)
	json.Unmarshal(wire["scope"], &manifest.Scope)
	json.Unmarshal(wire["icons"], &manifest.Icons)
	json.Unmarshal(wire["shortcuts"], &manifest.Shortcuts)
	if manifest.Lang != "ko" || manifest.ID != "/" || manifest.StartURL != "/" || manifest.Scope != "/" || len(manifest.Shortcuts) != 1 || manifest.Shortcuts[0].URL != "/new" {
		t.Fatal("install metadata")
	}
	apple, maskable := false, false
	for _, icon := range manifest.Icons {
		result := httptest.NewRecorder()
		BrowserHandler().ServeHTTP(result, httptest.NewRequest("GET", "https://gul.example"+icon.Src, nil))
		if result.Code != 200 {
			t.Fatal("icon delivery", icon.Src, result.Code)
		}
		image, err := png.Decode(bytes.NewReader(result.Body.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		size := image.Bounds().Dx()
		if icon.Sizes == "180x180" {
			if size != 180 || image.Bounds().Dy() != 180 {
				t.Fatal("Apple icon dimensions")
			}
			apple = true
		}
		if strings.Contains(" "+icon.Purpose+" ", " maskable ") {
			maskable = true
			if size != image.Bounds().Dy() {
				t.Fatal("maskable icon not square")
			}
			bg := image.At(0, 0)
			br, bgC, bb, _ := bg.RGBA()
			center := float64(size) / 2
			radius := float64(size) * .4
			for y := 0; y < size; y++ {
				for x := 0; x < size; x++ {
					r, g, b, a := image.At(x, y).RGBA()
					if a != 65535 {
						t.Fatal("maskable background must be opaque")
					}
					if r == br && g == bgC && b == bb {
						continue
					}
					dx, dy := float64(x)+.5-center, float64(y)+.5-center
					if dx*dx+dy*dy > radius*radius {
						t.Fatal("maskable foreground outside safe zone")
					}
				}
			}
		}
	}
	if !apple || !maskable {
		t.Fatal("required install icons absent")
	}
	worker := httptest.NewRecorder()
	BrowserHandler().ServeHTTP(worker, httptest.NewRequest("GET", "https://gul.example/assets/push-worker.js", nil))
	if worker.Code != 200 || !strings.HasPrefix(worker.Header().Get("Content-Type"), "text/javascript") ||
		!strings.Contains(worker.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatal("platform worker delivery")
	}
}
