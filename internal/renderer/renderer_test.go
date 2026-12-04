package renderer

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/kowalsky/opendeck-audio/internal/audio"
	"github.com/kowalsky/opendeck-audio/internal/slots"
)

func decodeSVGURI(t *testing.T, uri string) string {
	t.Helper()
	const prefix = "data:image/svg+xml;base64,"
	if !strings.HasPrefix(uri, prefix) {
		t.Fatalf("expected data:image/svg+xml;base64, prefix, got %q", uri[:min(40, len(uri))])
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, prefix))
	if err != nil {
		t.Fatalf("base64 decode failed: %v", err)
	}
	return string(raw)
}

func TestRenderAppMuteAndXMLEscaping(t *testing.T) {
	app := slots.AppEntry{
		Key:         "app&<1>",
		DisplayName: "Rock & Roll",
		Volume:      125,
		Muted:       false,
	}
	svg := decodeSVGURI(t, RenderAppMute(app, "", 150))
	if !strings.Contains(svg, "Rock &amp; Roll") {
		t.Fatalf("expected escaped app name in SVG, got: %s", svg)
	}
	if !strings.Contains(svg, "125%") {
		t.Fatalf("expected 125%% in SVG")
	}

	app.Muted = true
	mutedSVG := decodeSVGURI(t, RenderAppMute(app, "", 150))
	if !strings.Contains(mutedSVG, "MUTED") {
		t.Fatalf("expected MUTED badge in SVG")
	}
}

func TestRenderEmptyBlankVsDim(t *testing.T) {
	blank := decodeSVGURI(t, RenderEmpty("blank", 2))
	if !strings.Contains(blank, "#000000") || strings.Contains(blank, "SLOT 2") {
		t.Fatalf("unexpected blank SVG: %s", blank)
	}

	dim := decodeSVGURI(t, RenderEmpty("dim", 2))
	if !strings.Contains(dim, "SLOT 2") {
		t.Fatalf("expected SLOT 2 in dim SVG: %s", dim)
	}
}

func TestRenderVolPageMaster(t *testing.T) {
	app := slots.AppEntry{Key: "spotify", DisplayName: "Spotify", Volume: 80}
	upSVG := decodeSVGURI(t, RenderAppVolButton(app, true, true, 150))
	if !strings.Contains(upSVG, "Spotify") || !strings.Contains(upSVG, "80%") {
		t.Fatalf("unexpected VolUp SVG: %s", upSVG)
	}

	pageSVG := decodeSVGURI(t, RenderPageButton(true, 1, 2, 10))
	if !strings.Contains(pageSVG, "NEXT") || !strings.Contains(pageSVG, "1 / 2 (10)") {
		t.Fatalf("unexpected Page SVG: %s", pageSVG)
	}

	masterSVG := decodeSVGURI(t, RenderMaster(audio.MasterChannel{Volume: 65, Muted: false, Available: true}, true, "mute", 150))
	if !strings.Contains(masterSVG, "MIC") || !strings.Contains(masterSVG, "65%") {
		t.Fatalf("unexpected Master SVG: %s", masterSVG)
	}
}
