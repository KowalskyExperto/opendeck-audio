package slots

import (
	"testing"
	"time"

	"github.com/kowalsky/opendeck-audio/internal/audio"
)

func TestDynamicAppearDisappearWithGracePeriod(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	cfg := DefaultGlobalConfig()
	cfg.DisappearDelaySec = 3
	cfg.HideCorked = true

	mgr := NewManager(cfg, clock)
	mgr.SetPageSize(4)

	// 1. Spotify and Firefox start playing audio.
	mgr.UpdateSnapshot(audio.Snapshot{
		Streams: []audio.Stream{
			{ID: 1, AppKey: "spotify", DisplayName: "Spotify", Volume: 80, Corked: false},
			{ID: 2, AppKey: "firefox", DisplayName: "Firefox", Volume: 60, Corked: false},
		},
	})

	app1, ok := mgr.AppForSlot(1)
	if !ok || app1.DisplayName != "Spotify" {
		t.Fatalf("expected Spotify in slot 1, got %+v (%v)", app1, ok)
	}
	app2, ok := mgr.AppForSlot(2)
	if !ok || app2.DisplayName != "Firefox" {
		t.Fatalf("expected Firefox in slot 2, got %+v (%v)", app2, ok)
	}

	// 2. Spotify pauses (corked=true) at t+1s -> enters grace period, still visible!
	now = now.Add(1 * time.Second)
	nextExpiry := mgr.UpdateSnapshot(audio.Snapshot{
		Streams: []audio.Stream{
			{ID: 1, AppKey: "spotify", DisplayName: "Spotify", Volume: 80, Corked: true},
			{ID: 2, AppKey: "firefox", DisplayName: "Firefox", Volume: 60, Corked: false},
		},
	})
	if nextExpiry <= 0 {
		t.Fatalf("expected positive grace expiry duration, got %v", nextExpiry)
	}
	app1, ok = mgr.AppForSlot(1)
	if !ok || app1.DisplayName != "Spotify" || !app1.InGrace {
		t.Fatalf("expected Spotify in grace at slot 1, got %+v (%v)", app1, ok)
	}

	// 3. Advance past 3s grace period -> Spotify disappears, Firefox shifts to slot 1!
	now = now.Add(3 * time.Second)
	changed, _ := mgr.ReevaluateGrace()
	if !changed {
		t.Fatal("expected grace reevaluation to remove Spotify")
	}
	app1, ok = mgr.AppForSlot(1)
	if !ok || app1.DisplayName != "Firefox" {
		t.Fatalf("expected Firefox shifted to slot 1, got %+v (%v)", app1, ok)
	}
	if _, ok := mgr.AppForSlot(2); ok {
		t.Fatal("expected slot 2 to be empty after Spotify disappeared")
	}
}

func TestGroupingAndIgnoreList(t *testing.T) {
	now := time.Now()
	mgr := NewManager(DefaultGlobalConfig(), func() time.Time { return now })

	mgr.UpdateSnapshot(audio.Snapshot{
		Streams: []audio.Stream{
			{ID: 10, AppKey: "firefox", DisplayName: "Firefox", Volume: 60, Muted: false},
			{ID: 11, AppKey: "firefox", DisplayName: "Firefox", Volume: 80, Muted: true},
			{ID: 12, AppKey: "speech-dispatcher", DisplayName: "speech-dispatcher", Volume: 100},
		},
	})

	apps := mgr.VisibleApps()
	if len(apps) != 1 {
		t.Fatalf("expected 1 grouped app (speech-dispatcher ignored), got %d: %+v", len(apps), apps)
	}
	if len(apps[0].StreamIDs) != 2 || apps[0].Volume != 70 || apps[0].Muted {
		t.Fatalf("unexpected grouped entry: %+v", apps[0])
	}
}

func TestAutoSlotResolutionStreamDeckXL(t *testing.T) {
	// Stream Deck XL 3-row vertical channel strip across columns 0..2 (all Auto=0) + 1 pinned slot 5.
	refs := []KeyInstanceRef{
		{Context: "up-2", Action: ActionAppVolUp, Row: 0, Column: 2, HasCoords: true},
		{Context: "up-0", Action: ActionAppVolUp, Row: 0, Column: 0, HasCoords: true},
		{Context: "up-1", Action: ActionAppVolUp, Row: 0, Column: 1, HasCoords: true},
		{Context: "mute-1", Action: ActionAppMute, Row: 1, Column: 1, HasCoords: true},
		{Context: "mute-0", Action: ActionAppMute, Row: 1, Column: 0, HasCoords: true},
		{Context: "mute-2", Action: ActionAppMute, Row: 1, Column: 2, HasCoords: true},
		{Context: "down-0", Action: ActionAppVolDown, Row: 2, Column: 0, HasCoords: true},
		{Context: "down-pinned", Action: ActionAppVolDown, ExplicitSlot: 5, Row: 2, Column: 7, HasCoords: true},
	}

	resolved, pageSize := ResolveInstanceSlots(refs)
	if pageSize != 5 {
		t.Fatalf("expected inferred pageSize 5, got %d", pageSize)
	}
	want := map[string]int{
		"up-0":        1,
		"up-1":        2,
		"up-2":        3,
		"mute-0":      1,
		"mute-1":      2,
		"mute-2":      3,
		"down-0":      1,
		"down-pinned": 5,
	}
	for ctx, wantSlot := range want {
		if resolved[ctx] != wantSlot {
			t.Errorf("resolved[%q] = %d, want %d", ctx, resolved[ctx], wantSlot)
		}
	}
}

func TestPaginationAndAutoClamp(t *testing.T) {
	now := time.Now()
	cfg := DefaultGlobalConfig()
	cfg.DisappearDelaySec = 0
	mgr := NewManager(cfg, func() time.Time { return now })
	mgr.SetPageSize(2)

	mgr.UpdateSnapshot(audio.Snapshot{
		Streams: []audio.Stream{
			{ID: 1, AppKey: "a", DisplayName: "A", Volume: 50},
			{ID: 2, AppKey: "b", DisplayName: "B", Volume: 50},
			{ID: 3, AppKey: "c", DisplayName: "C", Volume: 50},
		},
	})

	cur, total, count := mgr.PageInfo()
	if cur != 1 || total != 2 || count != 3 {
		t.Fatalf("PageInfo = (%d,%d,%d), want (1,2,3)", cur, total, count)
	}
	if !mgr.NextPage() {
		t.Fatal("expected NextPage to succeed")
	}
	app, ok := mgr.AppForSlot(1)
	if !ok || app.DisplayName != "C" {
		t.Fatalf("expected C on page 2 slot 1, got %+v (%v)", app, ok)
	}

	// Remove C -> manager must clamp back to page 1 automatically!
	mgr.UpdateSnapshot(audio.Snapshot{
		Streams: []audio.Stream{
			{ID: 1, AppKey: "a", DisplayName: "A", Volume: 50},
		},
	})
	cur, total, _ = mgr.PageInfo()
	if cur != 1 || total != 1 {
		t.Fatalf("expected auto-clamp to page 1/1, got %d/%d", cur, total)
	}
}
