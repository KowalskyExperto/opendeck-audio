package audio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Stream represents a single PulseAudio/PipeWire playback stream (sink-input).
type Stream struct {
	ID          int
	AppKey      string // Stable normalized grouping key (lowercase)
	DisplayName string // Human-friendly app name
	RawName     string // Original application.name
	Binary      string // application.process.binary
	IconName    string // application.icon_name
	MediaName   string // media.name
	Volume      int    // Volume percentage (0..150+)
	Muted       bool
	Corked      bool // True when paused/inactive
}

// MasterChannel represents volume/mute state for a system default output or input.
type MasterChannel struct {
	Volume    int
	Muted     bool
	Available bool
}

// MasterState holds both default output (sink) and default microphone (source).
type MasterState struct {
	Sink   MasterChannel
	Source MasterChannel
}

// Snapshot is a full point-in-time view of Linux audio streams and master channels.
type Snapshot struct {
	Streams []Stream
	Master  MasterState
}

// Backend abstracts Linux audio control for testability.
type Backend interface {
	Snapshot(ctx context.Context) (Snapshot, error)
	SetStreamVolume(ctx context.Context, streamIDs []int, percent int) error
	SetStreamMute(ctx context.Context, streamIDs []int, muted bool) error
	SetMasterVolume(ctx context.Context, isSource bool, percent int) error
	SetMasterMute(ctx context.Context, isSource bool, muted bool) error
	Watch(ctx context.Context, onEvent func())
}

// PactlBackend controls PipeWire/PulseAudio using the pactl CLI.
type PactlBackend struct {
	PactlPath string
}

// NewPactlBackend creates a backend backed by `pactl` (works with PipeWire pipewire-pulse and PulseAudio).
func NewPactlBackend() *PactlBackend {
	return &PactlBackend{PactlPath: "pactl"}
}

func (b *PactlBackend) bin() string {
	if b.PactlPath != "" {
		return b.PactlPath
	}
	return "pactl"
}

func commandWithCLocale(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	env := os.Environ()
	filtered := make([]string, 0, len(env)+2)
	for _, kv := range env {
		if strings.HasPrefix(kv, "LC_ALL=") || strings.HasPrefix(kv, "LANG=") {
			continue
		}
		filtered = append(filtered, kv)
	}
	filtered = append(filtered, "LC_ALL=C", "LANG=C")
	cmd.Env = filtered
	return cmd
}

func (b *PactlBackend) runOutput(ctx context.Context, args ...string) ([]byte, error) {
	cmd := commandWithCLocale(ctx, b.bin(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("pactl %v: %w (%s)", args, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// Snapshot queries current sink-inputs and default sink/source levels concurrently.
func (b *PactlBackend) Snapshot(ctx context.Context) (Snapshot, error) {
	var (
		wg         sync.WaitGroup
		streams    []Stream
		streamsErr error
		master     MasterState
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		out, err := b.runOutput(ctx, "--format=json", "list", "sink-inputs")
		if err != nil {
			streamsErr = err
			return
		}
		streams, streamsErr = ParseSinkInputsJSON(out)
	}()

	go func() {
		defer wg.Done()
		master.Sink = b.queryMasterChannel(ctx, false)
	}()

	go func() {
		defer wg.Done()
		master.Source = b.queryMasterChannel(ctx, true)
	}()

	wg.Wait()
	if streamsErr != nil {
		return Snapshot{Master: master}, streamsErr
	}
	return Snapshot{
		Streams: streams,
		Master:  master,
	}, nil
}

func (b *PactlBackend) queryMasterChannel(ctx context.Context, isSource bool) MasterChannel {
	volCmd := "get-sink-volume"
	muteCmd := "get-sink-mute"
	target := "@DEFAULT_SINK@"
	if isSource {
		volCmd = "get-source-volume"
		muteCmd = "get-source-mute"
		target = "@DEFAULT_SOURCE@"
	}

	volOut, volErr := b.runOutput(ctx, volCmd, target)
	muteOut, muteErr := b.runOutput(ctx, muteCmd, target)
	if volErr != nil || muteErr != nil {
		return MasterChannel{Available: false}
	}

	return MasterChannel{
		Volume:    ParsePactlVolumeText(string(volOut)),
		Muted:     ParsePactlMuteText(string(muteOut)),
		Available: true,
	}
}

// SetStreamVolume sets the volume percentage on all provided sink-input IDs concurrently.
func (b *PactlBackend) SetStreamVolume(ctx context.Context, streamIDs []int, percent int) error {
	if len(streamIDs) == 0 {
		return nil
	}
	if percent < 0 {
		percent = 0
	}
	volArg := fmt.Sprintf("%d%%", percent)

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	for _, id := range streamIDs {
		wg.Add(1)
		go func(streamID int) {
			defer wg.Done()
			if _, err := b.runOutput(ctx, "set-sink-input-volume", strconv.Itoa(streamID), volArg); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	return firstErr
}

// SetStreamMute sets mute state on all provided sink-input IDs concurrently.
func (b *PactlBackend) SetStreamMute(ctx context.Context, streamIDs []int, muted bool) error {
	if len(streamIDs) == 0 {
		return nil
	}
	muteArg := "0"
	if muted {
		muteArg = "1"
	}

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	for _, id := range streamIDs {
		wg.Add(1)
		go func(streamID int) {
			defer wg.Done()
			if _, err := b.runOutput(ctx, "set-sink-input-mute", strconv.Itoa(streamID), muteArg); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	return firstErr
}

// SetMasterVolume sets volume percentage on @DEFAULT_SINK@ or @DEFAULT_SOURCE@.
func (b *PactlBackend) SetMasterVolume(ctx context.Context, isSource bool, percent int) error {
	if percent < 0 {
		percent = 0
	}
	volArg := fmt.Sprintf("%d%%", percent)
	if isSource {
		_, err := b.runOutput(ctx, "set-source-volume", "@DEFAULT_SOURCE@", volArg)
		return err
	}
	_, err := b.runOutput(ctx, "set-sink-volume", "@DEFAULT_SINK@", volArg)
	return err
}

// SetMasterMute sets mute state on @DEFAULT_SINK@ or @DEFAULT_SOURCE@.
func (b *PactlBackend) SetMasterMute(ctx context.Context, isSource bool, muted bool) error {
	muteArg := "0"
	if muted {
		muteArg = "1"
	}
	if isSource {
		_, err := b.runOutput(ctx, "set-source-mute", "@DEFAULT_SOURCE@", muteArg)
		return err
	}
	_, err := b.runOutput(ctx, "set-sink-mute", "@DEFAULT_SINK@", muteArg)
	return err
}

// Watch runs `pactl subscribe` with automatic debouncing and reconnection on PipeWire restart.
func (b *PactlBackend) Watch(ctx context.Context, onEvent func()) {
	triggerCh := make(chan struct{}, 1)
	notify := func() {
		select {
		case triggerCh <- struct{}{}:
		default:
		}
	}

	// Debounce rapid bursts of pactl events (~45ms) + 5s periodic safety sync.
	go func() {
		var debounce *time.Timer
		var debounceCh <-chan time.Time
		safety := time.NewTicker(5 * time.Second)
		defer safety.Stop()

		for {
			select {
			case <-ctx.Done():
				if debounce != nil {
					debounce.Stop()
				}
				return
			case <-triggerCh:
				if debounce == nil {
					debounce = time.NewTimer(45 * time.Millisecond)
					debounceCh = debounce.C
				} else {
					debounce.Reset(45 * time.Millisecond)
				}
			case <-debounceCh:
				debounceCh = nil
				debounce = nil
				onEvent()
			case <-safety.C:
				onEvent()
			}
		}
	}()

	backoff := 1 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}

		cmd := commandWithCLocale(ctx, b.bin(), "subscribe")
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			sleepWithContext(ctx, backoff)
			backoff = min(backoff*2, 5*time.Second)
			continue
		}

		if err := cmd.Start(); err != nil {
			sleepWithContext(ctx, backoff)
			backoff = min(backoff*2, 5*time.Second)
			continue
		}

		backoff = 1 * time.Second
		notify() // Refresh once connected to subscribe stream.

		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			if IsRelevantSubscribeEvent(line) {
				notify()
			}
		}
		_ = cmd.Wait()
		sleepWithContext(ctx, backoff)
		backoff = min(backoff*2, 5*time.Second)
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// IsRelevantSubscribeEvent returns true when a `pactl subscribe` line affects playback or master volume.
func IsRelevantSubscribeEvent(line string) bool {
	return strings.Contains(line, "on sink-input") ||
		strings.Contains(line, "on sink ") ||
		strings.Contains(line, "on source ") ||
		strings.Contains(line, "on server")
}

// --- JSON & text parsers ---

type rawVolumeChannel struct {
	Value        int    `json:"value"`
	ValuePercent string `json:"value_percent"`
}

type rawSinkInput struct {
	Index      int                         `json:"index"`
	Mute       bool                        `json:"mute"`
	Corked     bool                        `json:"corked"`
	Volume     map[string]rawVolumeChannel `json:"volume"`
	Properties map[string]string           `json:"properties"`
}

// ParseSinkInputsJSON parses the output of `pactl --format=json list sink-inputs`.
func ParseSinkInputsJSON(data []byte) ([]Stream, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil
	}

	var raw []rawSinkInput
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, fmt.Errorf("parse sink-inputs json: %w", err)
	}

	streams := make([]Stream, 0, len(raw))
	for _, item := range raw {
		props := item.Properties
		rawName := strings.TrimSpace(props["application.name"])
		binary := strings.TrimSpace(props["application.process.binary"])
		iconName := strings.TrimSpace(props["application.icon_name"])
		mediaName := strings.TrimSpace(props["media.name"])

		appKey, displayName := NormalizeAppIdentity(rawName, binary, iconName, mediaName, item.Index)

		streams = append(streams, Stream{
			ID:          item.Index,
			AppKey:      appKey,
			DisplayName: displayName,
			RawName:     rawName,
			Binary:      binary,
			IconName:    iconName,
			MediaName:   mediaName,
			Volume:      extractVolumePercent(item.Volume),
			Muted:       item.Mute,
			Corked:      item.Corked,
		})
	}
	return streams, nil
}

func extractVolumePercent(channels map[string]rawVolumeChannel) int {
	if len(channels) == 0 {
		return 100
	}
	var sum float64
	var count int
	for _, ch := range channels {
		if ch.ValuePercent != "" {
			s := strings.TrimSpace(strings.TrimSuffix(ch.ValuePercent, "%"))
			if v, err := strconv.ParseFloat(s, 64); err == nil {
				sum += v
				count++
				continue
			}
		}
		if ch.Value >= 0 {
			sum += (float64(ch.Value) / 65536.0) * 100.0
			count++
		}
	}
	if count == 0 {
		return 100
	}
	return int(math.Round(sum / float64(count)))
}

var volumePercentRe = regexp.MustCompile(`(\d+)%`)

// ParsePactlVolumeText extracts the average percentage from `pactl get-sink-volume` output.
func ParsePactlVolumeText(text string) int {
	matches := volumePercentRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return 0
	}
	sum := 0
	count := 0
	for _, m := range matches {
		if v, err := strconv.Atoi(m[1]); err == nil {
			sum += v
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return int(math.Round(float64(sum) / float64(count)))
}

// ParsePactlMuteText extracts mute status from `pactl get-sink-mute` output (`Mute: yes` / `Mute: no`).
func ParsePactlMuteText(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "yes") || strings.Contains(lower, "true")
}

// --- Smart Linux Application Identity Normalization ---

var alsaPluginRe = regexp.MustCompile(`(?i)^(?:alsa plug-in|pipewire alsa) \[(.+)\]$`)

var genericAppNames = map[string]bool{
	"webrtc voiceengine":       true,
	"chromium":                 true,
	"electron":                 true,
	"sdl application":          true,
	"simple directmedia layer": true,
	"openal soft":              true,
	"fmod":                     true,
	"fmod ex":                  true,
	"fmod studio":              true,
	"wine":                     true,
	"wine64-preloader":         true,
	"wine-preloader":           true,
	"playback":                 true,
	"audiostream":              true,
	"pulseaudio":               true,
	"pipewire":                 true,
	"pipewire alsa":            true,
	"pipewire-alsa":            true,
	"cubeb":                    true,
	"gstreamer":                true,
	"qt":                       true,
	"java":                     true,
}

var prettyNameOverrides = map[string]string{
	"firefox":           "Firefox",
	"firefox-esr":       "Firefox",
	"firefox-developer": "Firefox Dev",
	"librewolf":         "LibreWolf",
	"zen":               "Zen",
	"zen-bin":           "Zen",
	"google-chrome":     "Chrome",
	"chrome":            "Chrome",
	"chromium":          "Chromium",
	"brave":             "Brave",
	"brave-browser":     "Brave",
	"vivaldi":           "Vivaldi",
	"vivaldi-bin":       "Vivaldi",
	"opera":             "Opera",
	"spotify":           "Spotify",
	"spotifyd":          "Spotify",
	"discord":           "Discord",
	"discordcanary":     "Discord",
	"discordptb":        "Discord",
	"vesktop":           "Vesktop",
	"vencord":           "Vencord",
	"armcord":           "ArmCord",
	"dorion":            "Dorion",
	"vlc":               "VLC",
	"mpv":               "MPV",
	"obs":               "OBS",
	"obs-studio":        "OBS",
	"steam":             "Steam",
	"steamwebhelper":    "Steam",
	"telegram-desktop":  "Telegram",
	"telegram":          "Telegram",
	"slack":             "Slack",
	"zoom":              "Zoom",
	"teamspeak":         "TeamSpeak",
	"ts3client_linux_amd64": "TeamSpeak",
	"mumble":            "Mumble",
	"element-desktop":   "Element",
	"tidal-hifi":        "TIDAL",
	"stremio":           "Stremio",
	"kodi":              "Kodi",
	"rhythmbox":         "Rhythmbox",
	"audacious":         "Audacious",
	"strawberry":        "Strawberry",
	"clementine":        "Clementine",
	"amberol":           "Amberol",
	"elisa":             "Elisa",
	"deadbeef":          "DeaDBeeF",
	"lutris":            "Lutris",
	"heroic":            "Heroic",
	"bottles":           "Bottles",
	"code":              "VS Code",
	"codium":            "VSCodium",
	"audacity":          "Audacity",
	"reaper":            "REAPER",
	"blender":           "Blender",
	"kdenlive":          "Kdenlive",
	"davinci resolve":   "Resolve",
}

// NormalizeAppIdentity resolves a clean display name and stable lowercase grouping key.
func NormalizeAppIdentity(rawName, binary, iconName, mediaName string, fallbackID int) (appKey, displayName string) {
	cleanedRaw := strings.TrimSpace(rawName)
	if m := alsaPluginRe.FindStringSubmatch(cleanedRaw); len(m) == 2 {
		cleanedRaw = strings.TrimSpace(m[1])
	}

	cleanedBin := cleanBinaryName(binary)
	cleanedIcon := strings.TrimSpace(iconName)

	candidate := cleanedRaw
	if candidate == "" || genericAppNames[strings.ToLower(candidate)] {
		switch {
		case cleanedBin != "" && !genericAppNames[strings.ToLower(cleanedBin)]:
			candidate = cleanedBin
		case cleanedIcon != "" && !genericAppNames[strings.ToLower(cleanedIcon)]:
			candidate = cleanedIcon
		case cleanedRaw != "":
			candidate = cleanedRaw
		case mediaName != "":
			candidate = mediaName
		default:
			candidate = fmt.Sprintf("App #%d", fallbackID)
		}
	}

	lower := strings.ToLower(candidate)
	if pretty, ok := prettyNameOverrides[lower]; ok {
		return strings.ToLower(pretty), pretty
	}

	// Check if binary matches a known pretty override (e.g., Chromium browser binary is "brave").
	if cleanedBin != "" {
		if pretty, ok := prettyNameOverrides[strings.ToLower(cleanedBin)]; ok &&
			(cleanedRaw == "" || genericAppNames[strings.ToLower(cleanedRaw)] || strings.EqualFold(cleanedRaw, cleanedBin)) {
			return strings.ToLower(pretty), pretty
		}
	}

	// Clean up reverse-DNS style names (e.g. "com.spotify.Client" -> "Spotify").
	if strings.Count(candidate, ".") >= 2 && !strings.Contains(candidate, " ") {
		parts := strings.Split(candidate, ".")
		chosen := parts[len(parts)-1]
		if strings.EqualFold(chosen, "client") || strings.EqualFold(chosen, "desktop") || strings.EqualFold(chosen, "app") {
			if len(parts) >= 2 {
				chosen = parts[len(parts)-2]
			}
		}
		candidate = chosen
	}

	display := prettifyTitle(candidate)
	key := strings.ToLower(strings.TrimSpace(display))
	if key == "" {
		key = fmt.Sprintf("stream-%d", fallbackID)
		display = fmt.Sprintf("App #%d", fallbackID)
	}
	return key, display
}

func cleanBinaryName(binary string) string {
	b := strings.TrimSpace(binary)
	if b == "" {
		return ""
	}
	b = filepath.Base(b)
	for _, suffix := range []string{".exe", ".bin", ".x86_64", "-bin"} {
		if strings.HasSuffix(strings.ToLower(b), suffix) && len(b) > len(suffix) {
			b = b[:len(b)-len(suffix)]
		}
	}
	return strings.TrimSpace(b)
}

func prettifyTitle(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Preserve mixed-case names like "LibreWolf", "YouTube", "OBS Studio".
	hasUpper := false
	hasLower := false
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			hasUpper = true
		} else if r >= 'a' && r <= 'z' {
			hasLower = true
		}
	}
	if hasUpper && hasLower {
		return s
	}

	// Replace dashes/underscores with spaces and title-case words.
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) == 0 {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + strings.ToLower(w[1:])
	}
	return strings.Join(words, " ")
}
