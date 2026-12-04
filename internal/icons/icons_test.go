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

	// Minimal valid PNG header + bytes.
	fakePNG := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("IHDRtestdata")...)
	iconPath := filepath.Join(appsDir, "spotify-client.png")
	if err := os.WriteFile(iconPath, fakePNG, 0o644); err != nil {
		t.Fatal(err)
	}

	resolver := NewResolverWithRoots([]string{tmp}, "")
	uri := resolver.Resolve("", "spotify", "Spotify")
	if !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("expected png data URI, got %q", uri)
	}

	// Delete file and verify cache still returns the same URI.
	_ = os.Remove(iconPath)
	cached := resolver.Resolve("", "spotify", "Spotify")
	if cached != uri {
		t.Fatalf("expected cached URI %q, got %q", uri, cached)
	}

	// Missing app returns empty string gracefully.
	if miss := resolver.Resolve("nonexistent-app-xyz", "", ""); miss != "" {
		t.Fatalf("expected empty miss, got %q", miss)
	}
}
