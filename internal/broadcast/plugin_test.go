package broadcast

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"testing"
	"time"
)

type recordedCall struct {
	Port int
	Tool string
	Args map[string]any
}

type mockHost struct {
	now               time.Time
	globalSettings    map[string]any
	visuals           map[string][]VisualPatch
	registeredActions []Action
	timers            map[string]uint32
	logs              []string
	handler           func(req HTTPRequest) HTTPResponse
}

func newMockHost() *mockHost {
	return &mockHost{
		now:            time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC),
		globalSettings: map[string]any{},
		visuals:        make(map[string][]VisualPatch),
		timers:         make(map[string]uint32),
	}
}

func (m *mockHost) UpdateVisual(ctxID string, patch VisualPatch) {
	m.visuals[ctxID] = append(m.visuals[ctxID], patch)
}

func (m *mockHost) SaveSettings(_ string, _ map[string]any) error {
	return nil
}

func (m *mockHost) GetGlobalSettings() map[string]any {
	out := make(map[string]any, len(m.globalSettings))
	maps.Copy(out, m.globalSettings)
	return out
}

func (m *mockHost) SaveGlobalSettings(settings map[string]any) error {
	out := make(map[string]any, len(settings))
	maps.Copy(out, settings)
	m.globalSettings = out
	return nil
}

func (m *mockHost) RegisterActions(actions []Action) error {
	m.registeredActions = append([]Action(nil), actions...)
	return nil
}

func (m *mockHost) Log(msg string) {
	m.logs = append(m.logs, msg)
}

func (m *mockHost) HTTPRequest(req HTTPRequest) HTTPResponse {
	if m.handler != nil {
		return m.handler(req)
	}
	return HTTPResponse{Status: 0, Error: "connection refused"}
}

func (m *mockHost) SetTimer(timerID, _ string, intervalMs uint32) error {
	m.timers[timerID] = intervalMs
	return nil
}

func (m *mockHost) Now() time.Time {
	return m.now
}

func (m *mockHost) lastVisual(ctxID string) (VisualPatch, bool) {
	list := m.visuals[ctxID]
	if len(list) == 0 {
		return VisualPatch{}, false
	}
	return list[len(list)-1], true
}

type fakeBroadcastServer struct {
	port    int
	offline bool
	state   BroadcastState
	devices DeviceList
	calls   []recordedCall
	rawReqs []string
}

func newFakeServer(port int) *fakeBroadcastServer {
	s62 := 0.62
	s48 := 0.48
	z35 := 0.35
	w50 := 0.50
	s80 := 0.80
	ft := false
	return &fakeBroadcastServer{
		port: port,
		state: BroadcastState{
			Camera: map[string]EffectState{
				"background_blur":    {Enabled: true, Strength: &s48, Mode: "quality"},
				"background_replace": {Enabled: false, ImagePath: `C:\bg.png`},
				"background_remove":  {Enabled: false},
				"auto_frame":         {Enabled: false, Zoom: &z35},
				"eye_contact":        {Enabled: false},
				"virtual_key_light":  {Enabled: false, Warmth: &w50},
				"vignette":           {Enabled: false, Strength: &s80, FaceTracking: &ft},
			},
			Microphone: map[string]EffectState{
				"noise_removal":     {Enabled: true, Strength: &s62},
				"room_echo_removal": {Enabled: true, Strength: &s62},
				"studio_voice":      {Enabled: false, MicProfile: "default"},
			},
			Speaker: map[string]EffectState{
				"speaker_noise_removal": {Enabled: false, Strength: new(1.0)},
				"speaker_echo_removal":  {Enabled: false, Strength: new(1.0)},
			},
		},
		devices: DeviceList{
			Cameras: []CameraDevice{
				{
					ID:     "cam-facecam",
					Name:   "Elgato Facecam MK.2",
					Active: true,
					CurrentResolution: &CameraResolution{
						Width: 1920, Height: 1080, FrameRate: 30, Label: "1080p",
					},
					AvailableResolutions: []CameraResolution{
						{Width: 1920, Height: 1080, FrameRate: 30, Label: "1080p"},
						{Width: 1920, Height: 1080, FrameRate: 60, Label: "1080p"},
						{Width: 1280, Height: 720, FrameRate: 60, Label: "720p HD"},
					},
				},
			},
			Microphones: []AudioDevice{
				{ID: "mic-1", Name: "Realtek Mic", Active: true},
				{ID: "mic-2", Name: "GoXLR Chat Mic", Active: false},
			},
			Speakers: []AudioDevice{
				{ID: "spk-1", Name: "GoXLR System", Active: true},
			},
		},
	}
}

func (f *fakeBroadcastServer) handle(req HTTPRequest) HTTPResponse {
	u, err := url.Parse(req.URL)
	if err != nil {
		return HTTPResponse{Status: 0, Error: err.Error()}
	}
	portStr := fmt.Sprintf("%d", f.port)
	if f.offline || u.Port() != portStr {
		return HTTPResponse{Status: 0, Error: "connectex: connection refused"}
	}
	f.rawReqs = append(f.rawReqs, req.Body)

	var rpc rpcRequest
	if err := json.Unmarshal([]byte(req.Body), &rpc); err != nil {
		return HTTPResponse{Status: 400, Body: err.Error()}
	}
	argsMap, _ := rpc.Params.Arguments.(map[string]any)
	f.calls = append(f.calls, recordedCall{Port: f.port, Tool: rpc.Params.Name, Args: argsMap})

	switch rpc.Params.Name {
	case "get_broadcast_state":
		return okStructured(rpc.ID, f.state)

	case "set_effects":
		if action, _ := argsMap["action"].(string); action == "restore_previous_live" {
			return okStructured(rpc.ID, SetEffectsResult{
				Success: true,
				Event:   "live_effects_restored",
				State:   f.state,
			})
		}
		rawEffects, _ := json.Marshal(argsMap["effects"])
		var changes []EffectChange
		_ = json.Unmarshal(rawEffects, &changes)

		var skipped []EffectConflict
		for _, ch := range changes {
			meta, ok := effectRegistry[ch.EffectID]
			if !ok {
				continue
			}
			// Simulate Broadcast's conflict rejection if conflict is still enabled.
			if ch.Enabled {
				var conflicts []string
				for _, cid := range meta.conflicts {
					if st, found := f.state.effect(cid); found && st.Enabled {
						conflicts = append(conflicts, cid)
					}
				}
				if len(conflicts) > 0 {
					skipped = append(skipped, EffectConflict{EffectID: ch.EffectID, ConflictsWith: conflicts})
					continue
				}
			}
			f.applyEffectChange(meta.section, ch)
		}
		return okStructured(rpc.ID, SetEffectsResult{
			Success: len(skipped) == 0,
			State:   f.state,
			Skipped: skipped,
		})

	case "list_devices":
		return okStructured(rpc.ID, f.devices)

	case "set_active_device":
		kind, _ := argsMap["kind"].(string)
		devID, _ := argsMap["deviceId"].(string)
		f.devices.markActive(kind, devID, nil)
		return okStructured(rpc.ID, DeviceSwitchResult{Success: true, Changed: true})

	case "set_camera_resolution":
		devID, _ := argsMap["deviceId"].(string)
		w := int(argsMap["width"].(float64))
		h := int(argsMap["height"].(float64))
		fps := 0
		if fv, ok := argsMap["frameRate"].(float64); ok {
			fps = int(fv)
		}
		res := &CameraResolution{Width: w, Height: h, FrameRate: fps}
		f.devices.markActive("camera", devID, res)
		return okStructured(rpc.ID, ResolutionResult{Success: true, Changed: true, Resolution: res})

	default:
		return HTTPResponse{Status: 404, Body: "unknown tool"}
	}
}

func (f *fakeBroadcastServer) applyEffectChange(section string, ch EffectChange) {
	var m map[string]EffectState
	switch section {
	case "camera":
		m = f.state.Camera
	case "microphone":
		m = f.state.Microphone
	case "speaker":
		m = f.state.Speaker
	}
	st := m[ch.EffectID]
	st.Enabled = ch.Enabled
	if ch.Enabled && ch.Params != nil {
		if v, ok := ch.Params["strength"].(float64); ok {
			st.Strength = new(v)
		}
		if v, ok := ch.Params["zoom"].(float64); ok {
			st.Zoom = new(v)
		}
		if v, ok := ch.Params["warmth"].(float64); ok {
			st.Warmth = new(v)
		}
		if v, ok := ch.Params["mode"].(string); ok {
			st.Mode = v
		}
		if v, ok := ch.Params["micProfile"].(string); ok {
			st.MicProfile = v
		}
		if v, ok := ch.Params["imagePath"].(string); ok {
			st.ImagePath = v
		}
		if v, ok := ch.Params["faceTracking"].(bool); ok {
			st.FaceTracking = new(v)
		}
	}
	m[ch.EffectID] = st
}

func okStructured(id any, payload any) HTTPResponse {
	raw, _ := json.Marshal(payload)
	env, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"structuredContent": json.RawMessage(raw),
		},
	})
	return HTTPResponse{
		Status:  200,
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    string(env),
	}
}

func TestManifestPermissionsAndSchema(t *testing.T) {
	m := BuildManifest(nil)
	if m.UUID != PluginUUID {
		t.Fatalf("unexpected manifest UUID: %q", m.UUID)
	}
	if len(m.Permissions.AllowedHosts) != 10 {
		t.Fatalf("expected 10 allowedHosts (18100-18109), got %d", len(m.Permissions.AllowedHosts))
	}
	if m.Permissions.AllowedHosts[0] != "127.0.0.1:18100" || m.Permissions.AllowedHosts[9] != "127.0.0.1:18109" {
		t.Fatalf("unexpected allowedHosts range: %v", m.Permissions.AllowedHosts)
	}
	if len(m.Actions) != 7 {
		t.Fatalf("expected 7 actions, got %d", len(m.Actions))
	}
}

func TestPortAutoDiscoveryFallback(t *testing.T) {
	srv := newFakeServer(18102)
	host := newMockHost()
	host.handler = srv.handle

	p := NewPlugin(host)
	if err := p.OnStart(); err != nil {
		t.Fatalf("OnStart failed: %v", err)
	}
	if p.activePort != 18102 || !p.online {
		t.Fatalf("expected activePort=18102 online=true, got port=%d online=%v", p.activePort, p.online)
	}
	status := fmt.Sprint(host.globalSettings[SettingConnectionStatus])
	if !strings.Contains(status, "127.0.0.1:18102") {
		t.Fatalf("expected connectionStatus to mention 127.0.0.1:18102, got %q", status)
	}
	if len(host.registeredActions) != 7 {
		t.Fatalf("expected OnStart to call RegisterActions with 7 actions, got %d", len(host.registeredActions))
	}
}

func TestMicVoiceModeToggleAndConflictResolution(t *testing.T) {
	srv := newFakeServer(18100)
	host := newMockHost()
	host.handler = srv.handle

	p := NewPlugin(host)
	if err := p.OnStart(); err != nil {
		t.Fatalf("OnStart failed: %v", err)
	}

	settings := map[string]any{
		"actionMode":      "toggle",
		"micProfile":      "warm",
		"includeRoomEcho": true,
		"noiseStrength":   75,
		"echoStrength":    40,
	}
	if err := p.HandleEvent(ActionEvent{
		Type:       "willAppear",
		Context:    "mic-slot",
		ActionUUID: ActionMicVoiceMode,
		Settings:   settings,
	}); err != nil {
		t.Fatalf("willAppear: %v", err)
	}
	v, ok := host.lastVisual("mic-slot")
	if !ok || v.Subtitle == nil || *v.Subtitle != "Noise + Echo" {
		t.Fatalf("expected initial subtitle 'Noise + Echo', got %+v", v)
	}

	// First press: Noise + Echo -> Studio Voice (warm), disabling noise_removal & room_echo_removal in one batch.
	if err := p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "mic-slot",
		ActionUUID: ActionMicVoiceMode,
		Settings:   settings,
	}); err != nil {
		t.Fatalf("keyDown 1: %v", err)
	}
	if !srv.state.Microphone["studio_voice"].Enabled || srv.state.Microphone["studio_voice"].MicProfile != "warm" {
		t.Fatalf("expected studio_voice enabled with warm profile, got %+v", srv.state.Microphone["studio_voice"])
	}
	if srv.state.Microphone["noise_removal"].Enabled || srv.state.Microphone["room_echo_removal"].Enabled {
		t.Fatalf("expected noise_removal and room_echo_removal disabled, got noise=%v echo=%v",
			srv.state.Microphone["noise_removal"].Enabled, srv.state.Microphone["room_echo_removal"].Enabled)
	}
	v, _ = host.lastVisual("mic-slot")
	if v.Subtitle == nil || *v.Subtitle != "Studio (Warm)" || v.Flash != "ok" {
		t.Fatalf("unexpected visual after switching to studio voice: %+v", v)
	}

	// Verify disabled effects omitted "params" in raw JSON payload.
	lastReq := srv.rawReqs[len(srv.rawReqs)-1]
	if strings.Contains(lastReq, `"effectId":"noise_removal","enabled":false,"params"`) {
		t.Fatalf("disabled effect must omit params, got: %s", lastReq)
	}

	// Second press: Studio Voice -> Noise + Echo with configured 75% / 40% strengths.
	host.now = host.now.Add(2 * time.Second)
	if err := p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "mic-slot",
		ActionUUID: ActionMicVoiceMode,
		Settings:   settings,
	}); err != nil {
		t.Fatalf("keyDown 2: %v", err)
	}
	noise := srv.state.Microphone["noise_removal"]
	echo := srv.state.Microphone["room_echo_removal"]
	if !noise.Enabled || noise.Strength == nil || *noise.Strength != 0.75 {
		t.Fatalf("expected noise_removal enabled at 0.75, got %+v", noise)
	}
	if !echo.Enabled || echo.Strength == nil || *echo.Strength != 0.40 {
		t.Fatalf("expected room_echo_removal enabled at 0.40, got %+v", echo)
	}
	if srv.state.Microphone["studio_voice"].Enabled {
		t.Fatalf("expected studio_voice disabled")
	}

	// Verify includeRoomEcho: false leaves room_echo_removal untouched when switching to studio_voice.
	host.now = host.now.Add(2 * time.Second)
	settingsNoEcho := map[string]any{
		"actionMode":      "studio_voice",
		"micProfile":      "bright",
		"includeRoomEcho": false,
	}
	if err := p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "mic-slot",
		ActionUUID: ActionMicVoiceMode,
		Settings:   settingsNoEcho,
	}); err != nil {
		t.Fatalf("keyDown 3: %v", err)
	}
	if !srv.state.Microphone["room_echo_removal"].Enabled {
		t.Fatalf("expected room_echo_removal to remain enabled when includeRoomEcho=false")
	}
}

func TestToggleEffectAndConflictResolution(t *testing.T) {
	srv := newFakeServer(18100)
	host := newMockHost()
	host.handler = srv.handle

	p := NewPlugin(host)
	_ = p.OnStart()

	// background_blur starts enabled; enabling background_replace with autoResolveConflicts=true should succeed cleanly.
	settings := map[string]any{
		"effectId":             "background_replace",
		"mode":                 "on",
		"autoResolveConflicts": true,
		"imagePath":            `C:\custom\wall.png`,
	}
	if err := p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "fx-slot",
		ActionUUID: ActionToggleEffect,
		Settings:   settings,
	}); err != nil {
		t.Fatalf("keyDown: %v", err)
	}
	if srv.state.Camera["background_blur"].Enabled {
		t.Fatalf("expected background_blur auto-disabled")
	}
	rep := srv.state.Camera["background_replace"]
	if !rep.Enabled || rep.ImagePath != `C:\custom\wall.png` {
		t.Fatalf("expected background_replace enabled with custom imagePath, got %+v", rep)
	}
}

func TestEffectStrengthDialRotateAndPress(t *testing.T) {
	srv := newFakeServer(18100)
	host := newMockHost()
	host.handler = srv.handle

	p := NewPlugin(host)
	_ = p.OnStart()

	settings := map[string]any{
		"effectId":           "auto_frame",
		"stepPercent":        10,
		"autoEnableOnRotate": true,
	}
	_ = p.HandleEvent(ActionEvent{
		Type:       "willAppear",
		Context:    "dial-1",
		ActionUUID: ActionEffectDial,
		Controller: "Encoder",
		Settings:   settings,
	})

	// auto_frame starts disabled at zoom=0.35; rotating +3 ticks with step 10% -> 0.65 & auto-enabled.
	if err := p.HandleEvent(ActionEvent{
		Type:       "dialRotate",
		Context:    "dial-1",
		ActionUUID: ActionEffectDial,
		Controller: "Encoder",
		Settings:   settings,
		Ticks:      3,
	}); err != nil {
		t.Fatalf("dialRotate: %v", err)
	}
	af := srv.state.Camera["auto_frame"]
	if !af.Enabled || af.Zoom == nil || *af.Zoom != 0.65 {
		t.Fatalf("expected auto_frame enabled with zoom=0.65, got %+v", af)
	}
	v, _ := host.lastVisual("dial-1")
	if v.Feedback["value"] != "65%" {
		t.Fatalf("expected dial feedback value '65%%', got %+v", v.Feedback)
	}

	// Clamp to 1.0 on large positive tick.
	_ = p.HandleEvent(ActionEvent{
		Type:       "dialRotate",
		Context:    "dial-1",
		ActionUUID: ActionEffectDial,
		Controller: "Encoder",
		Settings:   settings,
		Ticks:      10,
	})
	if *srv.state.Camera["auto_frame"].Zoom != 1.0 {
		t.Fatalf("expected zoom clamped to 1.0, got %v", *srv.state.Camera["auto_frame"].Zoom)
	}

	// dialPress toggles auto_frame off while preserving zoom=1.0.
	host.now = host.now.Add(2 * time.Second)
	_ = p.HandleEvent(ActionEvent{
		Type:       "dialPress",
		Context:    "dial-1",
		ActionUUID: ActionEffectDial,
		Controller: "Encoder",
		Settings:   settings,
	})
	if srv.state.Camera["auto_frame"].Enabled {
		t.Fatalf("expected auto_frame disabled after dialPress")
	}
	if *srv.state.Camera["auto_frame"].Zoom != 1.0 {
		t.Fatalf("expected zoom preserved at 1.0, got %v", *srv.state.Camera["auto_frame"].Zoom)
	}
}

func TestBackgroundModeAndEffectPreset(t *testing.T) {
	srv := newFakeServer(18100)
	host := newMockHost()
	host.handler = srv.handle

	p := NewPlugin(host)
	_ = p.OnStart()

	// Cycle: starts at background_blur -> background_remove.
	bgSettings := map[string]any{"targetMode": "cycle"}
	_ = p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "bg-slot",
		ActionUUID: ActionBackgroundMode,
		Settings:   bgSettings,
	})
	if !srv.state.Camera["background_remove"].Enabled || srv.state.Camera["background_blur"].Enabled {
		t.Fatalf("expected background_remove active after cycle, got blur=%v remove=%v",
			srv.state.Camera["background_blur"].Enabled, srv.state.Camera["background_remove"].Enabled)
	}

	// Preset: mic_off disables all microphone effects.
	_ = p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "preset-slot",
		ActionUUID: ActionEffectPreset,
		Settings:   map[string]any{"presetType": "mic_off"},
	})
	if srv.state.Microphone["noise_removal"].Enabled || srv.state.Microphone["room_echo_removal"].Enabled || srv.state.Microphone["studio_voice"].Enabled {
		t.Fatalf("expected all mic effects off, got %+v", srv.state.Microphone)
	}

	// Preset: custom JSON batch.
	_ = p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "preset-slot",
		ActionUUID: ActionEffectPreset,
		Settings: map[string]any{
			"presetType":  "custom",
			"effectsJson": `[{"effectId":"eye_contact","enabled":true},{"effectId":"noise_removal","enabled":true,"params":{"strength":0.55}}]`,
		},
	})
	if !srv.state.Camera["eye_contact"].Enabled || !srv.state.Microphone["noise_removal"].Enabled {
		t.Fatalf("expected custom preset applied")
	}

	// Preset: restore_previous_live.
	_ = p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "preset-slot",
		ActionUUID: ActionEffectPreset,
		Settings:   map[string]any{"presetType": "restore_previous_live"},
	})
	if srv.calls[len(srv.calls)-1].Args["action"] != "restore_previous_live" {
		t.Fatalf("expected restore_previous_live call, got %+v", srv.calls[len(srv.calls)-1])
	}
}

func TestSwitchDeviceAndCameraResolution(t *testing.T) {
	srv := newFakeServer(18100)
	host := newMockHost()
	host.handler = srv.handle

	p := NewPlugin(host)
	_ = p.OnStart()

	// Verify Switch Device schema got populated with microphones.
	var switchAction Action
	for _, a := range host.registeredActions {
		if a.UUID == ActionSwitchDevice {
			switchAction = a
			break
		}
	}
	if len(switchAction.SettingsSchema) == 0 || len(switchAction.SettingsSchema[0].Options) < 4 {
		t.Fatalf("expected populated device options, got %+v", switchAction.SettingsSchema)
	}

	// Switch microphone to mic-2.
	devSettings := map[string]any{"device": "microphone||mic-2"}
	_ = p.HandleEvent(ActionEvent{
		Type:       "willAppear",
		Context:    "dev-slot",
		ActionUUID: ActionSwitchDevice,
		Settings:   devSettings,
	})
	_ = p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "dev-slot",
		ActionUUID: ActionSwitchDevice,
		Settings:   devSettings,
	})
	if !srv.devices.Microphones[1].Active || srv.devices.Microphones[0].Active {
		t.Fatalf("expected mic-2 active, got %+v", srv.devices.Microphones)
	}
	v, _ := host.lastVisual("dev-slot")
	if v.Subtitle == nil || *v.Subtitle != "Active" {
		t.Fatalf("expected 'Active' subtitle, got %+v", v)
	}

	// Switch active camera resolution to 1920x1080@60.
	resSettings := map[string]any{"preset": "1920x1080@60"}
	_ = p.HandleEvent(ActionEvent{
		Type:       "keyDown",
		Context:    "res-slot",
		ActionUUID: ActionCameraResolution,
		Settings:   resSettings,
	})
	cr := srv.devices.Cameras[0].CurrentResolution
	if cr == nil || cr.Width != 1920 || cr.Height != 1080 || cr.FrameRate != 60 {
		t.Fatalf("expected camera resolution 1920x1080@60, got %+v", cr)
	}
}

func TestTimerLifecycleAndOfflineRecovery(t *testing.T) {
	srv := newFakeServer(18100)
	host := newMockHost()
	host.handler = srv.handle

	p := NewPlugin(host)
	_ = p.OnStart()

	_ = p.HandleEvent(ActionEvent{
		Type:       "willAppear",
		Context:    "slot-1",
		ActionUUID: ActionMicVoiceMode,
	})
	if host.timers[timerPollState] != 3000 {
		t.Fatalf("expected poll timer armed at 3000ms, got %d", host.timers[timerPollState])
	}

	// Simulate Broadcast shutting down; OnTimer must not return an error and must show Offline.
	srv.offline = true
	if err := p.OnTimer(TimerEvent{TimerID: timerPollState}); err != nil {
		t.Fatalf("OnTimer should handle offline cleanly, got %v", err)
	}
	v, _ := host.lastVisual("slot-1")
	if v.Subtitle == nil || *v.Subtitle != "Offline" {
		t.Fatalf("expected Offline subtitle, got %+v", v)
	}

	// Simulate Broadcast coming back online; next OnTimer tick recovers state.
	srv.offline = false
	if err := p.OnTimer(TimerEvent{TimerID: timerPollState}); err != nil {
		t.Fatalf("OnTimer recovery failed: %v", err)
	}
	v, _ = host.lastVisual("slot-1")
	if v.Subtitle == nil || *v.Subtitle != "Noise + Echo" {
		t.Fatalf("expected recovered subtitle 'Noise + Echo', got %+v", v)
	}

	// Disappearing last slot cancels poll timer.
	_ = p.HandleEvent(ActionEvent{
		Type:       "willDisappear",
		Context:    "slot-1",
		ActionUUID: ActionMicVoiceMode,
	})
	if host.timers[timerPollState] != 0 {
		t.Fatalf("expected poll timer cancelled (0), got %d", host.timers[timerPollState])
	}
}

func TestConfigActionTestRefreshErrorWhenOffline(t *testing.T) {
	host := newMockHost()
	p := NewPlugin(host)

	err := p.HandleConfigAction(ConfigActionEvent{
		Action: SettingTestRefresh,
		Settings: map[string]any{
			SettingPort:            18100,
			SettingPollIntervalSec: 5,
		},
	})
	if err == nil {
		t.Fatalf("expected error when Broadcast is unreachable")
	}
	status := fmt.Sprint(host.globalSettings[SettingConnectionStatus])
	if !strings.Contains(status, "Offline") {
		t.Fatalf("expected Offline status saved, got %q", status)
	}
	if host.globalSettings[SettingPollIntervalSec] != 5 {
		t.Fatalf("expected pollIntervalSec=5 preserved, got %v", host.globalSettings[SettingPollIntervalSec])
	}
}
