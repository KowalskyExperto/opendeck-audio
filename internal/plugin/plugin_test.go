package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kowalsky/opendeck-audio/internal/audio"
	"github.com/kowalsky/opendeck-audio/internal/icons"
	"github.com/kowalsky/opendeck-audio/internal/openaction"
	"github.com/kowalsky/opendeck-audio/internal/slots"
	"github.com/kowalsky/opendeck-audio/internal/ws"
)

type mockBackend struct {
	mu           sync.Mutex
	snap         audio.Snapshot
	lastVolIDs   []int
	lastVol      int
	lastMuteIDs  []int
	lastMuted    bool
	watchTrigger chan struct{}
}

func newMockBackend(initial audio.Snapshot) *mockBackend {
	return &mockBackend{
		snap:         initial,
		watchTrigger: make(chan struct{}, 8),
	}
}

func (m *mockBackend) setSnapshot(s audio.Snapshot) {
	m.mu.Lock()
	m.snap = s
	m.mu.Unlock()
	select {
	case m.watchTrigger <- struct{}{}:
	default:
	}
}

func (m *mockBackend) Snapshot(_ context.Context) (audio.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snap, nil
}

func (m *mockBackend) SetStreamVolume(_ context.Context, ids []int, percent int) error {
	m.mu.Lock()
	m.lastVolIDs = append([]int(nil), ids...)
	m.lastVol = percent
	for i := range m.snap.Streams {
		for _, id := range ids {
			if m.snap.Streams[i].ID == id {
				m.snap.Streams[i].Volume = percent
			}
		}
	}
	m.mu.Unlock()
	return nil
}

func (m *mockBackend) SetStreamMute(_ context.Context, ids []int, muted bool) error {
	m.mu.Lock()
	m.lastMuteIDs = append([]int(nil), ids...)
	m.lastMuted = muted
	for i := range m.snap.Streams {
		for _, id := range ids {
			if m.snap.Streams[i].ID == id {
				m.snap.Streams[i].Muted = muted
			}
		}
	}
	m.mu.Unlock()
	return nil
}

func (m *mockBackend) SetMasterVolume(_ context.Context, _ bool, _ int) error { return nil }
func (m *mockBackend) SetMasterMute(_ context.Context, _ bool, _ bool) error  { return nil }

func (m *mockBackend) Watch(ctx context.Context, onEvent func()) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.watchTrigger:
			onEvent()
		}
	}
}

type outboundMsg struct {
	Event   string          `json:"event"`
	Context string          `json:"context"`
	Payload json.RawMessage `json:"payload"`
}

func TestEndToEndDynamicAudioFlow(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	_, port, _ := net.SplitHostPort(ln.Addr().String())

	serverConnCh := make(chan *ws.Conn, 1)
	go func() {
		rawConn, err := ln.Accept()
		if err != nil {
			return
		}
		sc, err := ws.UpgradeServer(rawConn)
		if err != nil {
			return
		}
		serverConnCh <- sc
	}()

	oaClient, err := openaction.Connect(openaction.LaunchArgs{
		Port:          port,
		PluginUUID:    "plugin-uuid-1",
		RegisterEvent: "registerPlugin",
	})
	if err != nil {
		t.Fatalf("openaction.Connect: %v", err)
	}
	defer oaClient.Close()

	serverConn := <-serverConnCh
	defer serverConn.Close()

	received := make(chan outboundMsg, 64)
	go func() {
		for {
			raw, err := serverConn.ReadText()
			if err != nil {
				return
			}
			var msg outboundMsg
			if json.Unmarshal(raw, &msg) == nil {
				received <- msg
			}
		}
	}()

	cfg := slots.DefaultGlobalConfig()
	cfg.DisappearDelaySec = 0.08 // Fast grace period for test
	slotMgr := slots.NewManager(cfg, nil)
	backend := newMockBackend(audio.Snapshot{})
	iconRes := icons.NewResolverWithRoots(nil, "")

	rt := New(oaClient, backend, slotMgr, iconRes)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rt.Run(ctx) }()

	sendEvent := func(v any) {
		b, _ := json.Marshal(v)
		if err := serverConn.WriteText(b); err != nil {
			t.Fatalf("server WriteText: %v", err)
		}
	}

	latestSVG := make(map[string]string)
	waitImageContaining := func(targetCtx, substr string) {
		t.Helper()
		if strings.Contains(latestSVG[targetCtx], substr) {
			return
		}
		deadline := time.After(2 * time.Second)
		for {
			select {
			case msg := <-received:
				if msg.Event == "setImage" {
					var p struct {
						Image string `json:"image"`
					}
					_ = json.Unmarshal(msg.Payload, &p)
					raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(p.Image, "data:image/svg+xml;base64,"))
					latestSVG[msg.Context] = string(raw)
					if strings.Contains(latestSVG[targetCtx], substr) {
						return
					}
				}
			case <-deadline:
				t.Fatalf("timed out waiting for context %q image containing %q (latest=%q)", targetCtx, substr, latestSVG[targetCtx])
			}
		}
	}

	// 1. Place Auto Vol+ and Auto Mute keys on column 0. Initially blank!
	sendEvent(map[string]any{
		"event":   "willAppear",
		"action":  slots.ActionAppVolUp,
		"context": "ctx-up-0",
		"payload": map[string]any{"coordinates": map[string]int{"row": 0, "column": 0}},
	})
	sendEvent(map[string]any{
		"event":   "willAppear",
		"action":  slots.ActionAppMute,
		"context": "ctx-mute-0",
		"payload": map[string]any{"coordinates": map[string]int{"row": 1, "column": 0}},
	})
	waitImageContaining("ctx-mute-0", "#000000")

	// 2. Spotify starts generating audio -> immediately appears on Slot 1!
	backend.setSnapshot(audio.Snapshot{
		Streams: []audio.Stream{
			{ID: 7, AppKey: "spotify", DisplayName: "Spotify", Volume: 70, Muted: false, Corked: false},
		},
	})
	waitImageContaining("ctx-mute-0", "Spotify")
	waitImageContaining("ctx-up-0", "70%")

	// 3. User presses Volume + -> optimistic update to 75% and backend called!
	sendEvent(map[string]any{
		"event":   "keyDown",
		"action":  slots.ActionAppVolUp,
		"context": "ctx-up-0",
	})
	sendEvent(map[string]any{
		"event":   "keyUp",
		"action":  slots.ActionAppVolUp,
		"context": "ctx-up-0",
	})
	waitImageContaining("ctx-mute-0", "75%")

	// 4. User short-presses Mute -> toggles mute!
	sendEvent(map[string]any{
		"event":   "keyDown",
		"action":  slots.ActionAppMute,
		"context": "ctx-mute-0",
	})
	sendEvent(map[string]any{
		"event":   "keyUp",
		"action":  slots.ActionAppMute,
		"context": "ctx-mute-0",
	})
	waitImageContaining("ctx-mute-0", "MUTED")

	// 5. Spotify stops generating audio -> disappears after 80ms grace period!
	backend.setSnapshot(audio.Snapshot{})
	waitImageContaining("ctx-mute-0", "#000000")
}
