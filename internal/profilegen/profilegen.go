package profilegen

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kowalsky/opendeck-audio/internal/slots"
)

const (
	pluginID       = "com.kowalsky.opendeck-audio.sdPlugin"
	starterPackID  = "com.amansprojects.starterpack.sdPlugin"
	switchProfUUID = "com.amansprojects.starterpack.switchprofile"
	xlKeyCount     = 32
	xlCols         = 8
)

// Layout identifies one of the built-in Stream Deck XL (4x8) profile layouts.
type Layout string

const (
	// LayoutBack7 places Switch Profile at (0,0), 7 dynamic app strips on columns 1..7 (rows 0..2),
	// and pagination + Master/Mic controls on row 3.
	LayoutBack7 Layout = "back7"

	// LayoutFull8 places 8 dynamic app strips across all columns 0..7 (rows 0..2),
	// and Switch Profile + pagination + Master/Mic controls on row 3.
	LayoutFull8 Layout = "full8"
)

// Options configures profile generation for OpenDeck.
type Options struct {
	DeviceID    string // OpenDeck device directory name (e.g. "sd-CL24J1A04002")
	BackProfile string // Target profile name for the Switch Profile key (default: "Default")
	Layout      Layout // LayoutBack7 (default) or LayoutFull8
}

// Profile mirrors OpenDeck's profile JSON format (<config_dir>/profiles/<device>/<name>.json).
type Profile struct {
	Infobars []any             `json:"infobars"`
	Keys     []*ActionInstance `json:"keys"`
	Sliders  []any             `json:"sliders"`
}

// ActionInstance mirrors OpenDeck's ActionInstance JSON struct.
type ActionInstance struct {
	Action       ActionMeta     `json:"action"`
	Children     any            `json:"children"`
	Context      string         `json:"context"`
	CurrentState int            `json:"current_state"`
	Settings     map[string]any `json:"settings"`
	States       []ActionState  `json:"states"`
}

// ActionMeta mirrors OpenDeck's Action metadata inside an ActionInstance.
type ActionMeta struct {
	Controllers             []string      `json:"controllers"`
	DisableAutomaticStates  bool          `json:"disable_automatic_states"`
	Encoder                 any           `json:"encoder"`
	Icon                    string        `json:"icon"`
	Name                    string        `json:"name"`
	Plugin                  string        `json:"plugin"`
	PropertyInspector       string        `json:"property_inspector"`
	States                  []ActionState `json:"states"`
	SupportedInMultiActions bool          `json:"supported_in_multi_actions"`
	Tooltip                 string        `json:"tooltip"`
	UUID                    string        `json:"uuid"`
	VisibleInActionList     bool          `json:"visible_in_action_list"`
}

// ActionState mirrors OpenDeck's ActionState JSON struct.
type ActionState struct {
	Alignment        string  `json:"alignment"`
	BackgroundColour string  `json:"background_colour"`
	Colour           string  `json:"colour"`
	Family           string  `json:"family"`
	Image            string  `json:"image"`
	ImageOverride    *string `json:"image_override"`
	ImageScale       int     `json:"image_scale"`
	Name             string  `json:"name"`
	Show             bool    `json:"show"`
	Size             int     `json:"size"`
	StrokeColour     string  `json:"stroke_colour"`
	StrokeSize       int     `json:"stroke_size"`
	Style            string  `json:"style"`
	Text             string  `json:"text"`
	TextOverride     *string `json:"text_override"`
	Underline        bool    `json:"underline"`
}

// GenerateStreamDeckXL builds a 32-key OpenDeck Profile for a Stream Deck XL (4x8).
func GenerateStreamDeckXL(opts Options) Profile {
	backProfile := strings.TrimSpace(opts.BackProfile)
	if backProfile == "" {
		backProfile = "Default"
	}
	layout := opts.Layout
	if layout != LayoutFull8 {
		layout = LayoutBack7
	}

	keys := make([]*ActionInstance, xlKeyCount)

	if layout == LayoutBack7 {
		// Row 0, Col 0: Return to Default profile.
		keys[keyIndex(0, 0)] = makeSwitchProfileKey(keyIndex(0, 0), opts.DeviceID, backProfile)

		// Columns 1..7, Rows 0..2: 7 dynamic vertical app channel strips (Auto slots 1..7).
		for col := 1; col < xlCols; col++ {
			keys[keyIndex(0, col)] = makePluginKey(keyIndex(0, col), slots.ActionAppVolUp, map[string]any{})
			keys[keyIndex(1, col)] = makePluginKey(keyIndex(1, col), slots.ActionAppMute, map[string]any{})
			keys[keyIndex(2, col)] = makePluginKey(keyIndex(2, col), slots.ActionAppVolDown, map[string]any{})
		}

		// Row 3: Pagination + System Master / Mic controls (2 keys left open on right).
		keys[keyIndex(3, 0)] = makePluginKey(keyIndex(3, 0), slots.ActionPagePrev, map[string]any{})
		keys[keyIndex(3, 1)] = makePluginKey(keyIndex(3, 1), slots.ActionMaster, map[string]any{"target": "sink", "mode": "mute"})
		keys[keyIndex(3, 2)] = makePluginKey(keyIndex(3, 2), slots.ActionPageNext, map[string]any{})
		keys[keyIndex(3, 3)] = makePluginKey(keyIndex(3, 3), slots.ActionMaster, map[string]any{"target": "sink", "mode": "down"})
		keys[keyIndex(3, 4)] = makePluginKey(keyIndex(3, 4), slots.ActionMaster, map[string]any{"target": "sink", "mode": "up"})
		keys[keyIndex(3, 5)] = makePluginKey(keyIndex(3, 5), slots.ActionMaster, map[string]any{"target": "source", "mode": "mute"})
	} else {
		// Columns 0..7, Rows 0..2: 8 dynamic vertical app channel strips (Auto slots 1..8).
		for col := 0; col < xlCols; col++ {
			keys[keyIndex(0, col)] = makePluginKey(keyIndex(0, col), slots.ActionAppVolUp, map[string]any{})
			keys[keyIndex(1, col)] = makePluginKey(keyIndex(1, col), slots.ActionAppMute, map[string]any{})
			keys[keyIndex(2, col)] = makePluginKey(keyIndex(2, col), slots.ActionAppVolDown, map[string]any{})
		}

		// Row 3: Return + Pagination + System Master / Mic controls.
		keys[keyIndex(3, 0)] = makeSwitchProfileKey(keyIndex(3, 0), opts.DeviceID, backProfile)
		keys[keyIndex(3, 1)] = makePluginKey(keyIndex(3, 1), slots.ActionPagePrev, map[string]any{})
		keys[keyIndex(3, 2)] = makePluginKey(keyIndex(3, 2), slots.ActionPageNext, map[string]any{})
		keys[keyIndex(3, 3)] = makePluginKey(keyIndex(3, 3), slots.ActionMaster, map[string]any{"target": "sink", "mode": "down"})
		keys[keyIndex(3, 4)] = makePluginKey(keyIndex(3, 4), slots.ActionMaster, map[string]any{"target": "sink", "mode": "mute"})
		keys[keyIndex(3, 5)] = makePluginKey(keyIndex(3, 5), slots.ActionMaster, map[string]any{"target": "sink", "mode": "up"})
		keys[keyIndex(3, 6)] = makePluginKey(keyIndex(3, 6), slots.ActionMaster, map[string]any{"target": "source", "mode": "mute"})
	}

	return Profile{
		Infobars: []any{},
		Keys:     keys,
		Sliders:  []any{},
	}
}

// MarshalProfile encodes a Profile as pretty-printed JSON matching OpenDeck formatting.
func MarshalProfile(p Profile) ([]byte, error) {
	return json.MarshalIndent(p, "", "  ")
}

// FindOpenDeckProfilesDir locates the OpenDeck profiles directory (native or Flatpak).
func FindOpenDeckProfilesDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	xdgCfg := os.Getenv("XDG_CONFIG_HOME")
	if xdgCfg == "" {
		xdgCfg = filepath.Join(home, ".config")
	}

	candidates := []string{
		filepath.Join(xdgCfg, "opendeck", "profiles"),
		filepath.Join(home, ".var", "app", "me.amankhanna.opendeck", "config", "opendeck", "profiles"),
	}
	for _, dir := range candidates {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("OpenDeck profiles directory not found in %v", candidates)
}

// DiscoverDeviceIDs returns sorted device subdirectories under the OpenDeck profiles directory.
func DiscoverDeviceIDs(profilesDir string) ([]string, error) {
	entries, err := os.ReadDir(profilesDir)
	if err != nil {
		return nil, err
	}
	var devices []string
	for _, e := range entries {
		if e.IsDir() {
			devices = append(devices, e.Name())
		}
	}
	sort.Strings(devices)
	if len(devices) == 0 {
		return nil, errors.New("no OpenDeck device profile directories found")
	}
	return devices, nil
}

// InstallProfile writes a generated Stream Deck XL profile JSON to disk and returns the output path.
func InstallProfile(profilesDir, deviceID, profileName string, opts Options) (string, error) {
	if deviceID == "" {
		devices, err := DiscoverDeviceIDs(profilesDir)
		if err != nil {
			return "", err
		}
		deviceID = devices[0]
		for _, d := range devices {
			if strings.HasPrefix(d, "sd-") {
				deviceID = d
				break
			}
		}
	}
	if strings.TrimSpace(profileName) == "" {
		profileName = "Dynamic Audio XL"
	}
	opts.DeviceID = deviceID

	prof := GenerateStreamDeckXL(opts)
	data, err := MarshalProfile(prof)
	if err != nil {
		return "", err
	}

	destDir := filepath.Join(profilesDir, deviceID)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	destPath := filepath.Join(destDir, profileName+".json")
	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return "", err
	}
	return destPath, nil
}

func keyIndex(row, col int) int {
	return row*xlCols + col
}

func defaultState(image string, show bool, alignment, text string) ActionState {
	return ActionState{
		Alignment:        alignment,
		BackgroundColour: "#000000",
		Colour:           "#FFFFFF",
		Family:           "Liberation Sans",
		Image:            image,
		ImageOverride:    nil,
		ImageScale:       100,
		Name:             "",
		Show:             show,
		Size:             16,
		StrokeColour:     "#000000",
		StrokeSize:       3,
		Style:            "Regular",
		Text:             text,
		TextOverride:     nil,
		Underline:        false,
	}
}

func makeSwitchProfileKey(idx int, deviceID, targetProfile string) *ActionInstance {
	img := "plugins/" + starterPackID + "/icons/switchProfile.png"
	metaState := defaultState(img, true, "middle", "")
	instState := defaultState(img, true, "top", targetProfile)

	settings := map[string]any{
		"anticlockwise": targetProfile,
		"clockwise":     targetProfile,
		"profile":       targetProfile,
	}
	if deviceID != "" {
		settings["device"] = deviceID
	}

	return &ActionInstance{
		Action: ActionMeta{
			Controllers:             []string{"Keypad", "Encoder"},
			DisableAutomaticStates:  false,
			Encoder:                 nil,
			Icon:                    img,
			Name:                    "Switch Profile",
			Plugin:                  starterPackID,
			PropertyInspector:       "plugins/" + starterPackID + "/propertyInspector/switchProfile.html",
			States:                  []ActionState{metaState},
			SupportedInMultiActions: true,
			Tooltip:                 "Switch the selected profile",
			UUID:                    switchProfUUID,
			VisibleInActionList:     true,
		},
		Children:     nil,
		Context:      fmt.Sprintf("Keypad.%d.0", idx),
		CurrentState: 0,
		Settings:     settings,
		States:       []ActionState{instState},
	}
}

type pluginActionSpec struct {
	Name    string
	Icon    string
	Tooltip string
}

var pluginActionSpecs = map[string]pluginActionSpec{
	slots.ActionAppMute: {
		Name:    "App: Mute & Info",
		Icon:    "plugins/" + pluginID + "/assets/action-app-mute.svg",
		Tooltip: "Shows an active audio application with icon, volume bar, and percentage. Press to mute/unmute; hold to reset volume.",
	},
	slots.ActionAppVolUp: {
		Name:    "App: Volume +",
		Icon:    "plugins/" + pluginID + "/assets/action-app-up.svg",
		Tooltip: "Increases the volume of the application dynamically assigned to this slot. Hold to repeat.",
	},
	slots.ActionAppVolDown: {
		Name:    "App: Volume -",
		Icon:    "plugins/" + pluginID + "/assets/action-app-down.svg",
		Tooltip: "Decreases the volume of the application dynamically assigned to this slot. Hold to repeat.",
	},
	slots.ActionPagePrev: {
		Name:    "Apps: Previous Page",
		Icon:    "plugins/" + pluginID + "/assets/action-page-prev.svg",
		Tooltip: "Switches dynamic app slots to the previous page when more audio apps are active than available slots.",
	},
	slots.ActionPageNext: {
		Name:    "Apps: Next Page",
		Icon:    "plugins/" + pluginID + "/assets/action-page-next.svg",
		Tooltip: "Switches dynamic app slots to the next page when more audio apps are active than available slots.",
	},
	slots.ActionMaster: {
		Name:    "System: Master / Mic",
		Icon:    "plugins/" + pluginID + "/assets/action-master.svg",
		Tooltip: "Controls the system default output sink or microphone source (Mute, Volume +, or Volume -).",
	},
}

func makePluginKey(idx int, actionUUID string, settings map[string]any) *ActionInstance {
	spec := pluginActionSpecs[actionUUID]
	st := defaultState(spec.Icon, false, "middle", "")
	if settings == nil {
		settings = map[string]any{}
	}

	return &ActionInstance{
		Action: ActionMeta{
			Controllers:             []string{"Keypad"},
			DisableAutomaticStates:  false,
			Encoder:                 nil,
			Icon:                    spec.Icon,
			Name:                    spec.Name,
			Plugin:                  pluginID,
			PropertyInspector:       "plugins/" + pluginID + "/pi/inspector.html",
			States:                  []ActionState{st},
			SupportedInMultiActions: true,
			Tooltip:                 spec.Tooltip,
			UUID:                    actionUUID,
			VisibleInActionList:     true,
		},
		Children:     nil,
		Context:      fmt.Sprintf("Keypad.%d.0", idx),
		CurrentState: 0,
		Settings:     settings,
		States:       []ActionState{st},
	}
}
