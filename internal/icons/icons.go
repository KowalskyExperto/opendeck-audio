package icons

import (
	"bytes"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Resolver locates and caches Linux XDG application icons as PNG data URIs.
type Resolver struct {
	searchRoots []string
	rsvgPath    string

	mu    sync.RWMutex
	cache map[string]string // normalized key -> "data:image/png;base64,..." or "" on miss
}

// NewResolver initializes an XDG icon resolver using standard Linux icon directories.
func NewResolver() *Resolver {
	home, _ := os.UserHomeDir()
	roots := defaultSearchRoots(home)
	rsvgPath, _ := exec.LookPath("rsvg-convert")
	return &Resolver{
		searchRoots: roots,
		rsvgPath:    rsvgPath,
		cache:       make(map[string]string),
	}
}

// NewResolverWithRoots creates a resolver targeting explicit directories (ideal for tests).
func NewResolverWithRoots(roots []string, rsvgPath string) *Resolver {
	return &Resolver{
		searchRoots: roots,
		rsvgPath:    rsvgPath,
		cache:       make(map[string]string),
	}
}

func defaultSearchRoots(home string) []string {
	var roots []string
	if home != "" {
		roots = append(roots,
			filepath.Join(home, ".local/share/icons/hicolor"),
			filepath.Join(home, ".local/share/icons"),
			filepath.Join(home, ".local/share/flatpak/exports/share/icons/hicolor"),
		)
	}
	roots = append(roots,
		"/usr/share/icons/hicolor",
		"/usr/share/icons/Papirus",
		"/usr/share/icons/Papirus-Dark",
		"/usr/share/icons/breeze/apps",
		"/usr/share/icons/Adwaita",
		"/var/lib/flatpak/exports/share/icons/hicolor",
		"/usr/share/pixmaps",
	)
	return roots
}

var iconAliases = map[string][]string{
	"spotify":  {"spotify", "spotify-client", "spotify-launcher", "com.spotify.Client"},
	"firefox":  {"firefox", "firefox-esr", "firefox-nightly", "org.mozilla.firefox"},
	"chrome":   {"google-chrome", "chromium", "chrome"},
	"chromium": {"chromium", "chromium-browser", "google-chrome"},
	"brave":    {"brave-browser", "brave-desktop", "brave"},
	"discord":  {"discord", "discord-canary", "com.discordapp.Discord"},
	"vesktop":  {"vesktop", "dev.vencord.Vesktop", "discord"},
	"vlc":      {"vlc", "org.videolan.VLC"},
	"mpv":      {"mpv", "io.mpv.Mpv"},
	"obs":      {"com.obsproject.Studio", "obs"},
	"steam":    {"steam", "steam_icon", "com.valvesoftware.Steam"},
	"telegram": {"telegram", "telegram-desktop", "org.telegram.desktop"},
	"slack":    {"slack", "com.slack.Slack"},
	"zoom":     {"Zoom", "zoom", "us.zoom.Zoom"},
	"zen":      {"zen-browser", "zen", "app.zen_browser.zen"},
	"vivaldi":  {"vivaldi", "vivaldi-stable"},
	"stremio":  {"stremio", "com.stremio.Stremio"},
	"kodi":     {"kodi", "tv.kodi.Kodi"},
	"element":  {"element-desktop", "im.riot.Riot"},
	"tidal":    {"tidal-hifi", "com.mastermindzh.tidal-hifi"},
	"lutris":   {"lutris", "net.lutris.Lutris"},
	"heroic":   {"heroic", "com.heroicgameslauncher.hgl"},
}

var preferredSizeDirs = []string{
	"64x64/apps",
	"96x96/apps",
	"128x128/apps",
	"48x48/apps",
	"256x256/apps",
	"32x32/apps",
	"64x64",
	"48x48",
	"128x128",
	"apps/64",
	"apps/48",
	"apps",
	"",
}

var svgSizeDirs = []string{
	"scalable/apps",
	"scalable",
	"apps/scalable",
	"apps",
	"",
}

// Resolve finds an application's icon as a `data:image/png;base64,...` URI, or returns "" if none found.
func (r *Resolver) Resolve(iconName, binary, displayName string) string {
	cacheKey := strings.ToLower(strings.TrimSpace(iconName)) + "|" +
		strings.ToLower(strings.TrimSpace(binary)) + "|" +
		strings.ToLower(strings.TrimSpace(displayName))

	r.mu.RLock()
	if cached, ok := r.cache[cacheKey]; ok {
		r.mu.RUnlock()
		return cached
	}
	r.mu.RUnlock()

	result := r.resolveUncached(iconName, binary, displayName)

	r.mu.Lock()
	// Bound cache size softly to avoid unbounded growth over weeks of uptime.
	if len(r.cache) > 512 {
		r.cache = make(map[string]string)
	}
	r.cache[cacheKey] = result
	r.mu.Unlock()

	return result
}

func (r *Resolver) resolveUncached(iconName, binary, displayName string) string {
	// If iconName is already an absolute file path, try it directly first.
	if filepath.IsAbs(iconName) {
		if uri := r.loadIconFile(iconName); uri != "" {
			return uri
		}
	}

	candidates := buildCandidateNames(iconName, binary, displayName)
	if len(candidates) == 0 {
		return ""
	}

	// Pass 1: Look for crisp PNG icons first (fast, universal in resvg + WebView).
	for _, root := range r.searchRoots {
		if !dirExists(root) {
			continue
		}
		for _, sub := range preferredSizeDirs {
			dir := root
			if sub != "" {
				dir = filepath.Join(root, sub)
			}
			if !dirExists(dir) {
				continue
			}
			for _, name := range candidates {
				path := filepath.Join(dir, name+".png")
				if uri := r.loadPNGFile(path); uri != "" {
					return uri
				}
			}
		}
	}

	// Pass 2: If rsvg-convert is available, look for SVG icons and rasterize once to 64x64 PNG.
	if r.rsvgPath != "" {
		for _, root := range r.searchRoots {
			if !dirExists(root) {
				continue
			}
			for _, sub := range svgSizeDirs {
				dir := root
				if sub != "" {
					dir = filepath.Join(root, sub)
				}
				if !dirExists(dir) {
					continue
				}
				for _, name := range candidates {
					path := filepath.Join(dir, name+".svg")
					if uri := r.loadSVGAsPNG(path); uri != "" {
						return uri
					}
				}
			}
		}
	}

	return ""
}

func buildCandidateNames(iconName, binary, displayName string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || strings.Contains(s, "/") {
			return
		}
		s = strings.TrimSuffix(s, ".png")
		s = strings.TrimSuffix(s, ".svg")
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}

	for _, raw := range []string{iconName, binary, displayName} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		lower := strings.ToLower(raw)
		add(raw)
		add(lower)
		add(strings.ReplaceAll(lower, " ", "-"))
		if aliases, ok := iconAliases[lower]; ok {
			for _, a := range aliases {
				add(a)
			}
		}
	}
	return out
}

func (r *Resolver) loadIconFile(path string) string {
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".png"):
		return r.loadPNGFile(path)
	case strings.HasSuffix(lower, ".svg") && r.rsvgPath != "":
		return r.loadSVGAsPNG(path)
	default:
		return ""
	}
}

func (r *Resolver) loadPNGFile(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 512*1024 {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 8 {
		return ""
	}
	// Verify PNG magic signature.
	if !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

func (r *Resolver) loadSVGAsPNG(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 512*1024 {
		return ""
	}
	cmd := exec.Command(r.rsvgPath, "-w", "64", "-h", "64", path)
	out, err := cmd.Output()
	if err != nil || len(out) < 8 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out)
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
