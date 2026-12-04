package renderer

import (
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"html"
	"strings"

	"github.com/kowalsky/opendeck-audio/internal/audio"
	"github.com/kowalsky/opendeck-audio/internal/slots"
)

const fontStack = "DejaVu Sans, Liberation Sans, Noto Sans, sans-serif"

var accentPalette = []string{
	"#38bdf8", // sky
	"#34d399", // emerald
	"#a78bfa", // violet
	"#fb923c", // orange
	"#f472b6", // pink
	"#2dd4bf", // teal
	"#facc15", // yellow
	"#60a5fa", // blue
	"#c084fc", // purple
	"#4ade80", // green
}

var brandColors = map[string]string{
	"spotify":  "#22c55e",
	"firefox":  "#f97316",
	"librewolf":"#38bdf8",
	"chrome":   "#3b82f6",
	"chromium": "#60a5fa",
	"brave":    "#fb7185",
	"discord":  "#818cf8",
	"vesktop":  "#818cf8",
	"vlc":      "#f97316",
	"mpv":      "#a855f7",
	"steam":    "#38bdf8",
	"obs":      "#94a3b8",
	"telegram": "#38bdf8",
	"slack":    "#e879f9",
	"tidal":    "#2dd4bf",
	"zen":      "#f472b6",
}

// AccentColor picks a consistent vibrant color for an application channel strip.
func AccentColor(appKey string) string {
	lower := strings.ToLower(strings.TrimSpace(appKey))
	if c, ok := brandColors[lower]; ok {
		return c
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(lower))
	return accentPalette[int(h.Sum32())%len(accentPalette)]
}

// EncodeSVG wraps raw SVG markup into a base64 data URI accepted by OpenDeck's setImage.
func EncodeSVG(svg string) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
}

// RenderEmpty renders an unassigned dynamic slot according to emptyStyle ("blank" or "dim").
func RenderEmpty(emptyStyle string, slotNumber int) string {
	if emptyStyle == "dim" {
		svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144">
  <rect width="144" height="144" fill="#090b10"/>
  <rect x="6" y="6" width="132" height="132" rx="16" fill="none" stroke="#182030" stroke-width="2" stroke-dasharray="6 6"/>
  <circle cx="72" cy="64" r="5" fill="#1e293b"/>
  <text x="72" y="96" text-anchor="middle" font-family="%s" font-size="16" font-weight="600" fill="#283548">SLOT %d</text>
</svg>`, fontStack, slotNumber)
		return EncodeSVG(svg)
	}
	// Pure black key so inactive apps visually disappear completely on Stream Deck XL.
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144"><rect width="144" height="144" fill="#000000"/></svg>`
	return EncodeSVG(svg)
}

// RenderAppMute renders the main App Mute & Info key (icon/monogram, app name, mute badge, volume % & bar).
func RenderAppMute(app slots.AppEntry, iconDataURI string, maxVolume int) string {
	accent := AccentColor(app.Key)
	barColor := accent
	if app.Muted {
		barColor = "#ef4444"
	} else if app.Volume > 100 {
		barColor = "#f59e0b"
	}

	bg := "#0d1117"
	borderColor := "#1e293b"
	if app.Muted {
		bg = "#1a0d10"
		borderColor = "#7f1d1d"
	} else if app.InGrace {
		borderColor = "#334155"
	}

	var iconBlock string
	if iconDataURI != "" {
		opacity := "1"
		if app.Muted {
			opacity = "0.42"
		}
		iconBlock = fmt.Sprintf(
			`<image x="46" y="20" width="52" height="52" opacity="%s" href="%s" xlink:href="%s" preserveAspectRatio="xMidYMid meet"/>`,
			opacity, iconDataURI, iconDataURI,
		)
	} else {
		initials := html.EscapeString(monogram(app.DisplayName))
		badgeFill := accent
		if app.Muted {
			badgeFill = "#7f1d1d"
		}
		iconBlock = fmt.Sprintf(
			`<rect x="46" y="20" width="52" height="52" rx="14" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="2.5"/>
  <text x="72" y="54" text-anchor="middle" font-family="%s" font-size="24" font-weight="700" fill="#f8fafc">%s</text>`,
			badgeFill, badgeFill, fontStack, initials,
		)
	}

	muteOverlay := ""
	if app.Muted {
		muteOverlay = `
  <rect x="34" y="34" width="76" height="24" rx="12" fill="#dc2626"/>
  <text x="72" y="51" text-anchor="middle" font-family="` + fontStack + `" font-size="13" font-weight="800" fill="#ffffff">MUTED</text>`
	}

	name := html.EscapeString(truncateName(app.DisplayName, 11))
	volText := fmt.Sprintf("%d%%", app.Volume)
	volFill := "#f8fafc"
	if app.Muted {
		volFill = "#fca5a5"
	} else if app.Volume > 100 {
		volFill = "#fbbf24"
	}

	barWidth, tickMark := volumeBarGeometry(app.Volume, maxVolume, 112)

	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="144" height="144" viewBox="0 0 144 144">
  <rect width="144" height="144" fill="%s"/>
  <rect x="3" y="3" width="138" height="138" rx="16" fill="none" stroke="%s" stroke-width="2.5"/>
  <rect x="16" y="7" width="112" height="5" rx="2.5" fill="%s"/>
  %s%s
  <text x="72" y="92" text-anchor="middle" font-family="%s" font-size="17" font-weight="700" fill="#e2e8f0">%s</text>
  <text x="72" y="114" text-anchor="middle" font-family="%s" font-size="19" font-weight="800" fill="%s">%s</text>
  <rect x="16" y="123" width="112" height="10" rx="5" fill="#1e293b"/>
  <rect x="16" y="123" width="%d" height="10" rx="5" fill="%s"/>%s
</svg>`,
		bg, borderColor, barColor,
		iconBlock, muteOverlay,
		fontStack, name,
		fontStack, volFill, volText,
		barWidth, barColor, tickMark,
	)
	return EncodeSVG(svg)
}

// RenderAppVolButton renders a dynamic Volume + or Volume - key for an active app slot.
func RenderAppVolButton(app slots.AppEntry, isUp bool, showAppInfo bool, maxVolume int) string {
	accent := AccentColor(app.Key)
	barColor := accent
	if app.Muted {
		barColor = "#ef4444"
	} else if app.Volume > 100 {
		barColor = "#f59e0b"
	}

	bg := "#0d1117"
	borderColor := "#1e293b"
	if app.Muted {
		bg = "#170c0f"
		borderColor = "#7f1d1d"
	}

	header := ""
	glyphCenterY := 72
	if showAppInfo {
		name := html.EscapeString(truncateName(app.DisplayName, 11))
		header = fmt.Sprintf(
			`<text x="72" y="34" text-anchor="middle" font-family="%s" font-size="16" font-weight="700" fill="#cbd5e1">%s</text>`,
			fontStack, name,
		)
		glyphCenterY = 74
	}

	glyph := ""
	if isUp {
		glyph = fmt.Sprintf(`
  <circle cx="72" cy="%d" r="27" fill="%s" fill-opacity="0.16" stroke="%s" stroke-width="2.5"/>
  <rect x="68" y="%d" width="8" height="30" rx="4" fill="#f8fafc"/>
  <rect x="57" y="%d" width="30" height="8" rx="4" fill="#f8fafc"/>`,
			glyphCenterY, barColor, barColor, glyphCenterY-15, glyphCenterY-4)
	} else {
		glyph = fmt.Sprintf(`
  <circle cx="72" cy="%d" r="27" fill="%s" fill-opacity="0.16" stroke="%s" stroke-width="2.5"/>
  <rect x="57" y="%d" width="30" height="8" rx="4" fill="#f8fafc"/>`,
			glyphCenterY, barColor, barColor, glyphCenterY-4)
	}

	volLabel := fmt.Sprintf("%d%%", app.Volume)
	if app.Muted {
		volLabel = "MUTED"
	}
	barWidth, tickMark := volumeBarGeometry(app.Volume, maxVolume, 112)

	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144">
  <rect width="144" height="144" fill="%s"/>
  <rect x="3" y="3" width="138" height="138" rx="16" fill="none" stroke="%s" stroke-width="2.5"/>
  <rect x="16" y="7" width="112" height="5" rx="2.5" fill="%s"/>
  %s%s
  <text x="72" y="117" text-anchor="middle" font-family="%s" font-size="15" font-weight="700" fill="#94a3b8">%s</text>
  <rect x="16" y="124" width="112" height="9" rx="4.5" fill="#1e293b"/>
  <rect x="16" y="124" width="%d" height="9" rx="4.5" fill="%s"/>%s
</svg>`,
		bg, borderColor, barColor,
		header, glyph,
		fontStack, volLabel,
		barWidth, barColor, tickMark,
	)
	return EncodeSVG(svg)
}

// RenderPageButton renders the Previous Page / Next Page navigation key.
func RenderPageButton(isNext bool, currentPage, totalPages, totalApps int) string {
	enabled := (isNext && currentPage < totalPages) || (!isNext && currentPage > 1)

	bg := "#0d1117"
	border := "#1e293b"
	arrowColor := "#334155"
	textColor := "#475569"
	badgeBg := "#111827"

	if enabled {
		border = "#38bdf8"
		arrowColor = "#f8fafc"
		textColor = "#e2e8f0"
		badgeBg = "#1e293b"
	}

	chevron := `<path d="M84 36 L54 62 L84 88" fill="none" stroke="` + arrowColor + `" stroke-width="10" stroke-linecap="round" stroke-linejoin="round"/>`
	label := "PREV"
	if isNext {
		chevron = `<path d="M60 36 L90 62 L60 88" fill="none" stroke="` + arrowColor + `" stroke-width="10" stroke-linecap="round" stroke-linejoin="round"/>`
		label = "NEXT"
	}

	pageText := fmt.Sprintf("%d / %d", currentPage, totalPages)
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144">
  <rect width="144" height="144" fill="%s"/>
  <rect x="3" y="3" width="138" height="138" rx="16" fill="none" stroke="%s" stroke-width="2.5"/>
  %s
  <text x="72" y="108" text-anchor="middle" font-family="%s" font-size="14" font-weight="700" fill="%s">%s</text>
  <rect x="34" y="114" width="76" height="20" rx="10" fill="%s"/>
  <text x="72" y="129" text-anchor="middle" font-family="%s" font-size="13" font-weight="700" fill="%s">%s (%d)</text>
</svg>`,
		bg, border, chevron,
		fontStack, textColor, label,
		badgeBg, fontStack, textColor, pageText, totalApps,
	)
	return EncodeSVG(svg)
}

// RenderMaster renders a System Master Output or Microphone control key.
func RenderMaster(ch audio.MasterChannel, isSource bool, mode string, maxVolume int) string {
	accent := "#a78bfa"
	title := "MASTER"
	if isSource {
		accent = "#2dd4bf"
		title = "MIC"
	}

	barColor := accent
	bg := "#0d1117"
	border := "#1e293b"
	if ch.Muted {
		barColor = "#ef4444"
		bg = "#1a0d10"
		border = "#7f1d1d"
	} else if ch.Volume > 100 {
		barColor = "#f59e0b"
	}

	var glyph string
	if isSource {
		// Microphone vector glyph
		glyph = fmt.Sprintf(`
  <rect x="61" y="24" width="22" height="36" rx="11" fill="%s"/>
  <path d="M49 52 C49 66 60 74 72 74 C84 74 95 66 95 52" fill="none" stroke="#e2e8f0" stroke-width="5" stroke-linecap="round"/>
  <line x1="72" y1="74" x2="72" y2="84" stroke="#e2e8f0" stroke-width="5" stroke-linecap="round"/>
  <line x1="58" y1="84" x2="86" y2="84" stroke="#e2e8f0" stroke-width="5" stroke-linecap="round"/>`, barColor)
	} else {
		// Speaker vector glyph
		glyph = fmt.Sprintf(`
  <path d="M42 44 L58 44 L76 28 L76 80 L58 64 L42 64 Z" fill="#e2e8f0"/>
  <path d="M87 40 C95 47 95 61 87 68" fill="none" stroke="%s" stroke-width="5" stroke-linecap="round"/>
  <path d="M97 31 C109 42 109 66 97 77" fill="none" stroke="%s" stroke-width="5" stroke-linecap="round"/>`, barColor, barColor)
	}

	if ch.Muted {
		glyph += `<line x1="38" y1="26" x2="106" y2="82" stroke="#ef4444" stroke-width="7" stroke-linecap="round"/>`
	}

	modeSuffix := ""
	switch mode {
	case "up":
		modeSuffix = " +"
	case "down":
		modeSuffix = " -"
	}

	volText := fmt.Sprintf("%d%%", ch.Volume)
	if !ch.Available {
		volText = "N/A"
	} else if ch.Muted {
		volText = "MUTED"
	}

	barWidth, tickMark := volumeBarGeometry(ch.Volume, maxVolume, 112)

	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144">
  <rect width="144" height="144" fill="%s"/>
  <rect x="3" y="3" width="138" height="138" rx="16" fill="none" stroke="%s" stroke-width="2.5"/>
  <rect x="16" y="7" width="112" height="5" rx="2.5" fill="%s"/>
  %s
  <text x="72" y="100" text-anchor="middle" font-family="%s" font-size="14" font-weight="700" fill="#cbd5e1">%s%s</text>
  <text x="72" y="118" text-anchor="middle" font-family="%s" font-size="17" font-weight="800" fill="#f8fafc">%s</text>
  <rect x="16" y="125" width="112" height="9" rx="4.5" fill="#1e293b"/>
  <rect x="16" y="125" width="%d" height="9" rx="4.5" fill="%s"/>%s
</svg>`,
		bg, border, barColor,
		glyph,
		fontStack, title, modeSuffix,
		fontStack, volText,
		barWidth, barColor, tickMark,
	)
	return EncodeSVG(svg)
}

func volumeBarGeometry(volume, maxVolume, totalWidth int) (barWidth int, tickSVG string) {
	if maxVolume < 100 {
		maxVolume = 100
	}
	clamped := volume
	if clamped < 0 {
		clamped = 0
	}
	if clamped > maxVolume {
		clamped = maxVolume
	}
	barWidth = (clamped * totalWidth) / maxVolume
	if maxVolume > 100 {
		tickX := 16 + (100*totalWidth)/maxVolume
		tickSVG = fmt.Sprintf(`<rect x="%d" y="122" width="2" height="12" fill="#f8fafc" fill-opacity="0.65"/>`, tickX)
	}
	return barWidth, tickSVG
}

func monogram(name string) string {
	words := strings.Fields(strings.TrimSpace(name))
	if len(words) == 0 {
		return "?"
	}
	if len(words) >= 2 {
		r1 := []rune(words[0])
		r2 := []rune(words[1])
		return strings.ToUpper(string(r1[0]) + string(r2[0]))
	}
	r := []rune(words[0])
	if len(r) >= 2 {
		return strings.ToUpper(string(r[:2]))
	}
	return strings.ToUpper(string(r[0]))
}

func truncateName(name string, maxRunes int) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) <= maxRunes {
		return string(r)
	}
	if maxRunes <= 1 {
		return string(r[:maxRunes])
	}
	return string(r[:maxRunes-1]) + "…"
}
