package audio

import "testing"

func TestParseSinkInputsJSON(t *testing.T) {
	sample := `[
		{
			"index": 42,
			"mute": false,
			"corked": false,
			"volume": {
				"front-left": {"value": 49152, "value_percent": "75%"},
				"front-right": {"value": 49152, "value_percent": "75%"}
			},
			"properties": {
				"application.name": "Firefox",
				"application.process.binary": "firefox",
				"application.icon_name": "firefox",
				"media.name": "YouTube"
			}
		},
		{
			"index": 43,
			"mute": true,
			"corked": true,
			"volume": {
				"front-left": {"value": 65536, "value_percent": "100%"}
			},
			"properties": {
				"application.name": "WEBRTC VoiceEngine",
				"application.process.binary": "vesktop",
				"application.icon_name": "vesktop"
			}
		}
	]`

	streams, err := ParseSinkInputsJSON([]byte(sample))
	if err != nil {
		t.Fatalf("ParseSinkInputsJSON error: %v", err)
	}
	if len(streams) != 2 {
		t.Fatalf("expected 2 streams, got %d", len(streams))
	}

	if streams[0].ID != 42 || streams[0].DisplayName != "Firefox" || streams[0].Volume != 75 || streams[0].Muted || streams[0].Corked {
		t.Fatalf("unexpected stream[0]: %+v", streams[0])
	}
	if streams[1].ID != 43 || streams[1].DisplayName != "Vesktop" || streams[1].AppKey != "vesktop" || !streams[1].Muted || !streams[1].Corked {
		t.Fatalf("unexpected stream[1]: %+v", streams[1])
	}
}

func TestNormalizeAppIdentity(t *testing.T) {
	cases := []struct {
		raw, bin, icon, media string
		wantKey, wantName     string
	}{
		{"ALSA plug-in [firefox]", "", "", "", "firefox", "Firefox"},
		{"PipeWire ALSA [mpv]", "", "", "", "mpv", "MPV"},
		{"PipeWire ALSA [wine64-preloader]", "Cyberpunk2077.exe", "", "", "cyberpunk2077", "Cyberpunk2077"},
		{"PipeWire ALSA", "spotify", "", "", "spotify", "Spotify"},
		{"WEBRTC VoiceEngine", "/usr/bin/vesktop", "", "", "vesktop", "Vesktop"},
		{"Chromium", "brave-browser", "", "", "brave", "Brave"},
		{"Wine", "Cyberpunk2077.exe", "", "", "cyberpunk2077", "Cyberpunk2077"},
		{"com.spotify.Client", "", "", "", "spotify", "Spotify"},
		{"vlc", "vlc", "vlc", "", "vlc", "VLC"},
		{"", "", "", "", "app #9", "App #9"},
	}

	for _, tc := range cases {
		gotKey, gotName := NormalizeAppIdentity(tc.raw, tc.bin, tc.icon, tc.media, 9)
		if gotKey != tc.wantKey || gotName != tc.wantName {
			t.Errorf("NormalizeAppIdentity(%q,%q,%q) = (%q,%q), want (%q,%q)",
				tc.raw, tc.bin, tc.icon, gotKey, gotName, tc.wantKey, tc.wantName)
		}
	}
}

func TestParsePactlTextHelpers(t *testing.T) {
	volOut := "Volume: front-left: 52428 /  80% / -5.81 dB,   front-right: 58982 /  90% / -2.75 dB"
	if got := ParsePactlVolumeText(volOut); got != 85 {
		t.Fatalf("ParsePactlVolumeText = %d, want 85", got)
	}
	if !ParsePactlMuteText("Mute: yes\n") {
		t.Fatal("expected Mute: yes to parse true")
	}
	if ParsePactlMuteText("Mute: no\n") {
		t.Fatal("expected Mute: no to parse false")
	}
	if !IsRelevantSubscribeEvent("Event 'new' on sink-input #52") {
		t.Fatal("expected sink-input event to be relevant")
	}
	if IsRelevantSubscribeEvent("Event 'change' on client #12") {
		t.Fatal("expected client event to be ignored")
	}
}
