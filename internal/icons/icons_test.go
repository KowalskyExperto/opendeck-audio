package icons

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePNGIconAndCache(t *testing.T) {
	tmp := t.TempDir()
	appsDir := filepath.Join(tmp, "64x64", "apps")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	fakePNG := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("fake-png-body")...)
	iconFile := filepath.Join(appsDir, "spotify-client.png")
	if err := os.WriteFile(iconFile, fakePNG, 0o644); err != nil {
		t.Fatal(err)
	}

	res := NewResolverWithRoots([]string{tmp}, "")

	uri := res.Resolve("", "spotify", "Spotify")
	if !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("expected data:image/png;base64 URI, got %q", uri)
	}

	_ = os.Remove(iconFile)
	cached := res.Resolve("", "spotify", "Spotify")
	if cached != uri {
		t.Fatalf("expected cached icon URI, got %q", cached)
	}

	if miss := res.Resolve("nonexistent-app-xyz", "", ""); miss != "" {
		t.Fatalf("expected empty string on miss, got %q", miss)
	}
}

func TestResolveViaDesktopEntryAndPrefixFallback(t *testing.T) {
	tmp := t.TempDir()
	iconRoot := filepath.Join(tmp, "icons")
	desktopDir := filepath.Join(tmp, "applications")
	appsDir := filepath.Join(iconRoot, "64x64", "apps")

	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}

	fakePNG := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("custom-icon")...)
	if err := os.WriteFile(filepath.Join(appsDir, "my-custom-player-icon.png"), fakePNG, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appsDir, "acme-nightly.png"), fakePNG, 0o644); err != nil {
		t.Fatal(err)
	}

	desktopContent := `[Desktop Entry]
Type=Application
Name=Cool Music Player
Exec=/usr/bin/coolplayer %U
StartupWMClass=cool-player
Icon=my-custom-player-icon

[Desktop Action quit]
Name=Quit
`
	if err := os.WriteFile(filepath.Join(desktopDir, "coolplayer.desktop"), []byte(desktopContent), 0o644); err != nil {
		t.Fatal(err)
	}

	res := NewResolverForTest([]string{iconRoot}, []string{desktopDir}, "")

	// Resolved via .desktop Name / Exec -> Icon=my-custom-player-icon
	if uri := res.Resolve("", "coolplayer", "Cool Music Player"); !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("expected .desktop icon match, got %q", uri)
	}

	// Resolved via prefix fallback ("acme" -> "acme-nightly.png")
	if uri := res.Resolve("", "acme", "Acme"); !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("expected prefix fallback icon match, got %q", uri)
	}
}
