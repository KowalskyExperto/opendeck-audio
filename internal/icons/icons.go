package icons

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Resolver locates and caches Linux XDG application icons as PNG data URIs.
type Resolver struct {
	searchRoots []string
	desktopDirs []string
	rsvgPath    string

	desktopOnce  sync.Once
	desktopExact map[string][]string // exact normalized key (name/exec/wmclass/stem) -> icon names
	desktopFirst map[string][]string // first word of Name/stem -> icon names (secondary match)

	mu    sync.RWMutex
	cache map[string]string // normalized key -> "data:image/png;base64,..." or "" on miss
}

// NewResolver initializes an XDG icon resolver using standard Linux icon and .desktop directories.
func NewResolver() *Resolver {
	home, _ := os.UserHomeDir()
	rsvgPath, _ := exec.LookPath("rsvg-convert")
	return &Resolver{
		searchRoots: defaultSearchRoots(home),
		desktopDirs: defaultDesktopDirs(home),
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

// NewResolverForTest creates a resolver with explicit icon roots and .desktop directories.
func NewResolverForTest(roots, desktopDirs []string, rsvgPath string) *Resolver {
	return &Resolver{
		searchRoots: roots,
		desktopDirs: desktopDirs,
		rsvgPath:    rsvgPath,
		cache:       make(map[string]string),
	}
}

func defaultDesktopDirs(home string) []string {
	var dirs []string
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local/share/applications"),
			filepath.Join(home, ".local/share/flatpak/exports/share/applications"),
		)
	}
	dirs = append(dirs,
		"/usr/local/share/applications",
		"/usr/share/applications",
		"/var/lib/flatpak/exports/share/applications",
	)
	return dirs
}

func defaultSearchRoots(home string) []string {
	seen := make(map[string]bool)
	var roots []string
	add := func(p string) {
		if p == "" || seen[p] || !dirExists(p) {
			return
		}
		seen[p] = true
		roots = append(roots, p)
	}

	// Priority 1: User hicolor & Flatpak user hicolor.
	if home != "" {
		add(filepath.Join(home, ".local/share/icons/hicolor"))
		add(filepath.Join(home, ".local/share/flatpak/exports/share/icons/hicolor"))
	}

	// Priority 2: System hicolor & Flatpak system hicolor (most upstream app icons live here).
	add("/usr/share/icons/hicolor")
	add("/var/lib/flatpak/exports/share/icons/hicolor")

	// Priority 3: Well-known desktop themes (including KDE breeze-plus, Papirus, Adwaita).
	preferredThemes := []string{
		"breeze-plus",
		"breeze-plus-dark",
		"breeze",
		"breeze-dark",
		"Papirus",
		"Papirus-Dark",
		"Adwaita",
	}
	for _, base := range iconThemeBases(home) {
		for _, theme := range preferredThemes {
			add(filepath.Join(base, theme))
		}
	}

	// Priority 4: Any other installed non-cursor icon theme discovered dynamically.
	for _, base := range iconThemeBases(home) {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			lower := strings.ToLower(e.Name())
			if strings.Contains(lower, "cursor") || lower == "default" || lower == "locolor" {
				continue
			}
			names = append(names, e.Name())
		}
		sort.Strings(names)
		for _, name := range names {
			add(filepath.Join(base, name))
		}
	}

	// Priority 5: Legacy pixmaps and user icon root.
	add("/usr/share/pixmaps")
	if home != "" {
		add(filepath.Join(home, ".local/share/icons"))
	}
	return roots
}

func iconThemeBases(home string) []string {
	var bases []string
	if home != "" {
		bases = append(bases, filepath.Join(home, ".local/share/icons"))
	}
	bases = append(bases, "/usr/share/icons")
	return bases
}

var iconAliases = map[string][]string{
	"spotify":  {"spotify", "spotify-client", "spotify-launcher", "com.spotify.Client"},
	"firefox":  {"firefox", "firefox-esr", "firefox-developer-edition", "firefox-nightly", "org.mozilla.firefox"},
	"chrome":   {"google-chrome", "google-chrome-stable", "chromium", "chrome"},
	"chromium": {"chromium", "chromium-browser", "google-chrome"},
	"brave":    {"brave-browser", "brave-origin", "brave-desktop", "brave-nightly", "brave-beta", "brave"},
	"discord":  {"discord", "discord-canary", "discord-ptb", "com.discordapp.Discord"},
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
	"apps/64",
	"apps/48",
	"apps/32",
	"64x64",
	"48x48",
	"128x128",
	"apps",
	"",
}

var svgSizeDirs = []string{
	"scalable/apps",
	"apps/48",
	"apps/64",
	"apps/32",
	"apps/scalable",
	"scalable",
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

	candidates := r.buildCandidateNames(iconName, binary, displayName)
	if len(candidates) == 0 {
		return ""
	}

	// Check if any .desktop-resolved candidate is itself an absolute path.
	for _, name := range candidates {
		if filepath.IsAbs(name) {
			if uri := r.loadIconFile(name); uri != "" {
				return uri
			}
		}
	}

	// Pass 1: Exact PNG match across search roots (fast, universal in resvg + WebView).
	for _, root := range r.searchRoots {
		if !dirExists(root) {
			continue
		}
		for _, sub := range preferredSizeDirs {
			dir := joinSub(root, sub)
			if !dirExists(dir) {
				continue
			}
			for _, name := range candidates {
				if filepath.IsAbs(name) {
					continue
				}
				if uri := r.loadPNGFile(filepath.Join(dir, name+".png")); uri != "" {
					return uri
				}
			}
		}
	}

	// Pass 2: Exact SVG match (rasterized once to 64x64 PNG via rsvg-convert).
	if r.rsvgPath != "" {
		for _, root := range r.searchRoots {
			if !dirExists(root) {
				continue
			}
			for _, sub := range svgSizeDirs {
				dir := joinSub(root, sub)
				if !dirExists(dir) {
					continue
				}
				for _, name := range candidates {
					if filepath.IsAbs(name) {
						continue
					}
					if uri := r.loadSVGAsPNG(filepath.Join(dir, name+".svg")); uri != "" {
						return uri
					}
				}
			}
		}
	}

	// Pass 3: Prefix / variant fallback (e.g., "brave" -> "brave-origin.png", "zen" -> "zen-browser.png").
	if uri := r.findPrefixIcon(candidates); uri != "" {
		return uri
	}

	return ""
}

func (r *Resolver) findPrefixIcon(candidates []string) string {
	// Only match meaningful stems (>= 3 chars) to avoid accidental false positives.
	var prefixes []string
	for _, c := range candidates {
		lc := strings.ToLower(c)
		if len(lc) < 3 || filepath.IsAbs(c) {
			continue
		}
		prefixes = append(prefixes, lc)
	}
	if len(prefixes) == 0 {
		return ""
	}

	for _, root := range r.searchRoots {
		if !dirExists(root) {
			continue
		}
		for _, sub := range preferredSizeDirs {
			dir := joinSub(root, sub)
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, pfx := range prefixes {
				for _, e := range entries {
					if e.IsDir() {
						continue
					}
					fn := e.Name()
					lfn := strings.ToLower(fn)
					if !strings.HasSuffix(lfn, ".png") {
						continue
					}
					stem := strings.TrimSuffix(lfn, ".png")
					if strings.HasPrefix(stem, pfx+"-") || strings.HasPrefix(stem, pfx+"_") || strings.HasSuffix(stem, "."+pfx) {
						if uri := r.loadPNGFile(filepath.Join(dir, fn)); uri != "" {
							return uri
						}
					}
				}
			}
		}
	}

	if r.rsvgPath != "" {
		for _, root := range r.searchRoots {
			if !dirExists(root) {
				continue
			}
			for _, sub := range svgSizeDirs {
				dir := joinSub(root, sub)
				entries, err := os.ReadDir(dir)
				if err != nil {
					continue
				}
				for _, pfx := range prefixes {
					for _, e := range entries {
						if e.IsDir() {
							continue
						}
						fn := e.Name()
						lfn := strings.ToLower(fn)
						if !strings.HasSuffix(lfn, ".svg") {
							continue
						}
						stem := strings.TrimSuffix(lfn, ".svg")
						if strings.HasPrefix(stem, pfx+"-") || strings.HasPrefix(stem, pfx+"_") || strings.HasSuffix(stem, "."+pfx) {
							if uri := r.loadSVGAsPNG(filepath.Join(dir, fn)); uri != "" {
								return uri
							}
						}
					}
				}
			}
		}
	}
	return ""
}

func (r *Resolver) buildCandidateNames(iconName, binary, displayName string) []string {
	r.ensureDesktopIndex()

	seen := make(map[string]bool)
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if !filepath.IsAbs(s) {
			if strings.Contains(s, "/") {
				return
			}
			s = strings.TrimSuffix(s, ".png")
			s = strings.TrimSuffix(s, ".svg")
		}
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}

	binBase := ""
	if b := strings.TrimSpace(binary); b != "" {
		binBase = filepath.Base(b)
	}

	rawKeys := []string{iconName, binBase, displayName}

	// 1. Direct names, lowercase, hyphenated, and known aliases.
	for _, raw := range rawKeys {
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

	// 2. Exact matches from Linux .desktop files (Name, Exec binary, StartupWMClass, filename stem).
	for _, raw := range rawKeys {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" {
			continue
		}
		for _, ic := range r.desktopExact[lower] {
			add(ic)
		}
		hyphen := strings.ReplaceAll(lower, " ", "-")
		if hyphen != lower {
			for _, ic := range r.desktopExact[hyphen] {
				add(ic)
			}
		}
	}

	// 3. Secondary matches from .desktop first-word / prefix (e.g. "Brave" -> brave-origin.desktop "Name=Brave Origin").
	for _, raw := range rawKeys {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" {
			continue
		}
		for _, ic := range r.desktopFirst[lower] {
			add(ic)
		}
	}

	return out
}

func (r *Resolver) ensureDesktopIndex() {
	r.desktopOnce.Do(func() {
		r.desktopExact = make(map[string][]string)
		r.desktopFirst = make(map[string][]string)

		for _, dir := range r.desktopDirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".desktop") {
					continue
				}
				r.indexDesktopFile(filepath.Join(dir, e.Name()))
			}
		}
	})
}

func (r *Resolver) indexDesktopFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	var (
		inMain  bool
		name    string
		execCmd string
		icon    string
		wmClass string
		noDisp  bool
	)

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inMain = (line == "[Desktop Entry]")
			continue
		}
		if !inMain {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "Name":
			name = v
		case "Exec":
			execCmd = v
		case "Icon":
			icon = v
		case "StartupWMClass":
			wmClass = v
		case "NoDisplay":
			noDisp = strings.EqualFold(v, "true")
		}
	}

	if icon == "" || noDisp {
		return
	}

	addExact := func(key string) {
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "" {
			return
		}
		for _, existing := range r.desktopExact[key] {
			if existing == icon {
				return
			}
		}
		r.desktopExact[key] = append(r.desktopExact[key], icon)
	}
	addFirst := func(key string) {
		key = strings.ToLower(strings.TrimSpace(key))
		if len(key) < 3 {
			return
		}
		for _, existing := range r.desktopFirst[key] {
			if existing == icon {
				return
			}
		}
		r.desktopFirst[key] = append(r.desktopFirst[key], icon)
	}

	stem := strings.TrimSuffix(filepath.Base(path), ".desktop")
	addExact(stem)
	if parts := strings.Split(stem, "-"); len(parts) > 1 {
		addFirst(parts[0])
	}

	if name != "" {
		addExact(name)
		if fields := strings.Fields(name); len(fields) > 0 {
			addFirst(fields[0])
		}
	}
	if wmClass != "" {
		addExact(wmClass)
		if parts := strings.Split(wmClass, "-"); len(parts) > 1 {
			addFirst(parts[0])
		}
	}
	if execBin := extractExecBinary(execCmd); execBin != "" {
		addExact(execBin)
		if parts := strings.Split(execBin, "-"); len(parts) > 1 {
			addFirst(parts[0])
		}
	}
}

func extractExecBinary(execLine string) string {
	fields := strings.Fields(execLine)
	for _, f := range fields {
		f = strings.Trim(f, `"'`)
		if f == "" || strings.Contains(f, "=") {
			continue
		}
		base := filepath.Base(f)
		if base == "env" || base == "flatpak" || base == "sh" || base == "bash" {
			continue
		}
		return base
	}
	return ""
}

func joinSub(root, sub string) string {
	if sub == "" {
		return root
	}
	return filepath.Join(root, sub)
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
