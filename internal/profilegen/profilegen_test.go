package profilegen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kowalsky/opendeck-audio/internal/slots"
)

func TestGenerateBack7Layout(t *testing.T) {
	prof := GenerateStreamDeckXL(Options{
		DeviceID:    "sd-TESTXL001",
		BackProfile: "Default",
		Layout:      LayoutBack7,
	})

	if len(prof.Keys) != 32 {
		t.Fatalf("expected 32 keys for Stream Deck XL, got %d", len(prof.Keys))
	}

	// Row 0, Col 0 -> Switch Profile to Default
	back := prof.Keys[0]
	if back == nil || back.Action.UUID != switchProfUUID {
		t.Fatalf("expected Switch Profile at key 0, got %+v", back)
	}
	if back.Settings["profile"] != "Default" || back.Settings["device"] != "sd-TESTXL001" {
		t.Errorf("unexpected Switch Profile settings: %+v", back.Settings)
	}

	// Cols 1..7, Rows 0..2 -> 7 complete dynamic app strips
	for col := 1; col < 8; col++ {
		if k := prof.Keys[0*8+col]; k == nil || k.Action.UUID != slots.ActionAppVolUp {
			t.Errorf("expected Vol+ at (0,%d), got %+v", col, k)
		}
		if k := prof.Keys[1*8+col]; k == nil || k.Action.UUID != slots.ActionAppMute {
			t.Errorf("expected Mute at (1,%d), got %+v", col, k)
		}
		if k := prof.Keys[2*8+col]; k == nil || k.Action.UUID != slots.ActionAppVolDown {
			t.Errorf("expected Vol- at (2,%d), got %+v", col, k)
		}
	}

	// Row 3 -> Prev, Master Mute, Next, Master -, Master +, Mic Mute
	if prof.Keys[24].Action.UUID != slots.ActionPagePrev {
		t.Errorf("expected PagePrev at key 24")
	}
	if prof.Keys[25].Action.UUID != slots.ActionMaster || prof.Keys[25].Settings["mode"] != "mute" {
		t.Errorf("expected Master mute at key 25")
	}
	if prof.Keys[26].Action.UUID != slots.ActionPageNext {
		t.Errorf("expected PageNext at key 26")
	}
	if prof.Keys[29].Action.UUID != slots.ActionMaster || prof.Keys[29].Settings["target"] != "source" {
		t.Errorf("expected Mic mute at key 29")
	}
	if prof.Keys[30] != nil || prof.Keys[31] != nil {
		t.Errorf("expected keys 30..31 to remain free")
	}
}

func TestGenerateFull8LayoutAndInstall(t *testing.T) {
	tmp := t.TempDir()
	devDir := filepath.Join(tmp, "sd-TESTXL002")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}

	outPath, err := InstallProfile(tmp, "", "Dynamic Audio XL", Options{
		BackProfile: "Default",
		Layout:      LayoutFull8,
	})
	if err != nil {
		t.Fatalf("InstallProfile failed: %v", err)
	}

	wantPath := filepath.Join(devDir, "Dynamic Audio XL.json")
	if outPath != wantPath {
		t.Fatalf("outPath = %q, want %q", outPath, wantPath)
	}

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed Profile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("generated profile is invalid JSON: %v", err)
	}
	if len(parsed.Keys) != 32 {
		t.Fatalf("expected 32 keys, got %d", len(parsed.Keys))
	}
	if parsed.Keys[0] == nil || parsed.Keys[0].Action.UUID != slots.ActionAppVolUp {
		t.Errorf("expected full8 layout to start with Vol+ at key 0")
	}
	if parsed.Keys[24] == nil || parsed.Keys[24].Action.UUID != switchProfUUID {
		t.Errorf("expected Switch Profile at key 24 in full8 layout")
	}
}
