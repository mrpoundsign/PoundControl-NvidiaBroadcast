package broadcast

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	timerPollState      = "poll-state"
	defaultPollSec      = 3
	minPollSec          = 1
	maxPollSec          = 60
	freshStateMaxAge    = 1500 * time.Millisecond
	devicePollFrequency = 3
)

type effectMeta struct {
	id        string
	section   string
	label     string
	paramKey  string
	conflicts []string
}

var effectRegistry = map[string]effectMeta{
	"noise_removal":          {id: "noise_removal", section: "microphone", label: "Noise", paramKey: "strength", conflicts: []string{"studio_voice"}},
	"room_echo_removal":      {id: "room_echo_removal", section: "microphone", label: "Echo", paramKey: "strength"},
	"studio_voice":           {id: "studio_voice", section: "microphone", label: "Studio Voice", conflicts: []string{"noise_removal"}},
	"speaker_noise_removal":  {id: "speaker_noise_removal", section: "speaker", label: "Spk Noise", paramKey: "strength"},
	"speaker_echo_removal":   {id: "speaker_echo_removal", section: "speaker", label: "Spk Echo", paramKey: "strength"},
	"background_blur":        {id: "background_blur", section: "camera", label: "Bg Blur", paramKey: "strength", conflicts: []string{"background_replace", "background_remove"}},
	"background_replace":     {id: "background_replace", section: "camera", label: "Bg Replace", conflicts: []string{"background_blur", "background_remove"}},
	"background_remove":      {id: "background_remove", section: "camera", label: "Bg Remove", conflicts: []string{"background_blur", "background_replace"}},
	"auto_frame":             {id: "auto_frame", section: "camera", label: "Auto Frame", paramKey: "zoom"},
	"eye_contact":            {id: "eye_contact", section: "camera", label: "Eye Contact"},
	"virtual_key_light":      {id: "virtual_key_light", section: "camera", label: "Key Light", paramKey: "warmth"},
	"vignette":               {id: "vignette", section: "camera", label: "Vignette", paramKey: "strength"},
	"video_noise_removal":    {id: "video_noise_removal", section: "camera", label: "Vid Noise"},
	"video_super_resolution": {id: "video_super_resolution", section: "camera", label: "Super Res"},
	"video_frame_generation": {id: "video_frame_generation", section: "camera", label: "Frame Gen"},
}

type slotState struct {
	ctxID      string
	actionUUID string
	controller string
	settings   map[string]any
}

// Plugin implements the PoundControl NVIDIA Broadcast plugin lifecycle and event handlers.
type Plugin struct {
	host   Host
	client *Client

	mu             sync.Mutex
	hydrated       bool
	configuredPort int
	activePort     int
	pollIntervalMs uint32
	armedPollMs    uint32
	pollTicks      int
	online         bool
	lastErr        string
	slots          map[string]*slotState
	lastState      *BroadcastState
	lastStateAt    time.Time
	lastDevices    *DeviceList
}

// NewPlugin creates a new NVIDIA Broadcast plugin instance bound to the given Host.
func NewPlugin(host Host) *Plugin {
	return &Plugin{
		host:           host,
		client:         NewClient(host),
		configuredPort: DefaultPort,
		activePort:     DefaultPort,
		pollIntervalMs: defaultPollSec * 1000,
		slots:          make(map[string]*slotState),
	}
}

// OnStart probes the local NVIDIA Broadcast gateway, populates hardware device dropdowns, and updates status.
func (p *Plugin) OnStart() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.ensureHydratedLocked()
	_ = p.discoverAndRefreshLocked()
	return nil
}

// HandleGlobalSettings handles changes saved from Settings -> NVIDIA Broadcast.
func (p *Plugin) HandleGlobalSettings(gs map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.applyGlobalConfigLocked(gs)
	p.hydrated = true
	p.reconcilePollTimerLocked()
	return nil
}

// HandleConfigAction handles button clicks on Settings -> NVIDIA Broadcast.
func (p *Plugin) HandleConfigAction(ev ConfigActionEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.ensureHydratedLocked()
	if len(ev.Settings) > 0 {
		p.applyGlobalConfigLocked(ev.Settings)
	}

	if ev.Action != SettingTestRefresh {
		return fmt.Errorf("unknown config action %q", ev.Action)
	}

	err := p.discoverAndRefreshLocked()
	p.renderAllSlotsLocked("")
	if err != nil {
		return err
	}
	return nil
}

// HandleEvent processes deck slot lifecycle, button presses, and encoder dial events.
func (p *Plugin) HandleEvent(ev ActionEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.ensureHydratedLocked()

	switch ev.Type {
	case "willAppear":
		slot := p.upsertSlotLocked(ev)
		p.reconcilePollTimerLocked()
		if p.lastState == nil {
			_ = p.discoverAndRefreshLocked()
		} else if (slot.actionUUID == ActionSwitchDevice || slot.actionUUID == ActionCameraResolution) && p.lastDevices == nil {
			_ = p.refreshDevicesLocked()
		}
		p.renderSlotLocked(slot, "")

	case "didReceiveSettings":
		slot := p.upsertSlotLocked(ev)
		p.renderSlotLocked(slot, "")

	case "willDisappear":
		delete(p.slots, ev.Context)
		p.reconcilePollTimerLocked()

	case "keyDown":
		slot := p.upsertSlotLocked(ev)
		p.handleKeyDownLocked(slot)

	case "keyUp":
		return nil

	case "dialRotate":
		slot := p.upsertSlotLocked(ev)
		if slot.actionUUID == ActionEffectDial {
			p.handleEffectDialRotateLocked(slot, ev.Ticks)
		}

	case "dialPress":
		slot := p.upsertSlotLocked(ev)
		if slot.actionUUID == ActionEffectDial {
			p.handleEffectDialPressLocked(slot)
		} else {
			p.handleKeyDownLocked(slot)
		}
	}
	return nil
}

// OnTimer handles shared periodic state polling while Broadcast slots are visible.
func (p *Plugin) OnTimer(tev TimerEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if tev.TimerID != timerPollState {
		return nil
	}
	if len(p.slots) == 0 {
		p.reconcilePollTimerLocked()
		return nil
	}

	p.pollTicks++
	port := p.currentPortLocked()
	state, err := p.client.GetBroadcastState(port, "all")
	if err != nil {
		// If the user started Broadcast on a fallback port after startup, re-probe quietly.
		if discPort, discState, derr := p.client.DiscoverPort(p.configuredPort); derr == nil {
			port = discPort
			state = discState
			err = nil
		}
	}
	if err != nil {
		wasOnline := p.online
		p.online = false
		p.lastErr = err.Error()
		if wasOnline {
			p.host.Log("NVIDIA Broadcast offline: " + err.Error())
		}
		p.renderAllSlotsLocked("")
		return nil
	}

	wasOffline := !p.online
	p.activePort = port
	p.online = true
	p.lastErr = ""
	p.lastState = &state
	p.lastStateAt = p.host.Now()

	if p.hasDeviceSlotLocked() && (p.lastDevices == nil || p.pollTicks%devicePollFrequency == 0 || wasOffline) {
		_ = p.refreshDevicesLocked()
	}

	p.renderAllSlotsLocked("")
	return nil
}

func (p *Plugin) ensureHydratedLocked() {
	if p.hydrated {
		return
	}
	gs := p.host.GetGlobalSettings()
	p.applyGlobalConfigLocked(gs)
	p.hydrated = true
}

func (p *Plugin) applyGlobalConfigLocked(gs map[string]any) {
	if port, ok := settingInt(gs, SettingPort); ok {
		p.configuredPort = NormalizePort(port)
	} else if p.configuredPort == 0 {
		p.configuredPort = DefaultPort
	}
	if sec, ok := settingInt(gs, SettingPollIntervalSec); ok {
		sec = max(minPollSec, min(maxPollSec, sec))
		p.pollIntervalMs = uint32(sec) * 1000
	} else if p.pollIntervalMs == 0 {
		p.pollIntervalMs = defaultPollSec * 1000
	}
}

func (p *Plugin) currentPortLocked() int {
	if p.activePort >= MinPort && p.activePort <= MaxPort {
		return p.activePort
	}
	return NormalizePort(p.configuredPort)
}

func (p *Plugin) discoverAndRefreshLocked() error {
	port, state, err := p.client.DiscoverPort(p.configuredPort)
	if err != nil {
		p.online = false
		p.lastErr = err.Error()
		p.persistConnectionStatusLocked(fmt.Sprintf("Offline — start NVIDIA Broadcast 2.3+ (probed ports %d–%d)", MinPort, MaxPort))
		return err
	}

	p.activePort = port
	p.online = true
	p.lastErr = ""
	p.lastState = &state
	p.lastStateAt = p.host.Now()

	if err := p.refreshDevicesLocked(); err != nil {
		p.host.Log("NVIDIA Broadcast list_devices warning: " + err.Error())
	}

	status := fmt.Sprintf("Connected on 127.0.0.1:%d", port)
	if p.lastDevices != nil {
		status = fmt.Sprintf("Connected on 127.0.0.1:%d (%d cam, %d mic, %d spk)",
			port, len(p.lastDevices.Cameras), len(p.lastDevices.Microphones), len(p.lastDevices.Speakers))
	}
	p.persistConnectionStatusLocked(status)
	return nil
}

func (p *Plugin) refreshDevicesLocked() error {
	devices, err := p.client.ListDevices(p.currentPortLocked(), "all")
	if err != nil {
		return err
	}
	p.lastDevices = &devices
	if err := p.host.RegisterActions(BuildActions(&devices)); err != nil {
		p.host.Log("pc_register_actions warning: " + err.Error())
	}
	return nil
}

func (p *Plugin) persistConnectionStatusLocked(status string) {
	pollSec := int(p.pollIntervalMs / 1000)
	if pollSec < minPollSec {
		pollSec = defaultPollSec
	}
	err := p.host.SaveGlobalSettings(map[string]any{
		SettingPort:             NormalizePort(p.configuredPort),
		SettingPollIntervalSec:  pollSec,
		SettingConnectionStatus: status,
		SettingTestRefresh: map[string]any{
			"label":    "Test Connection & Refresh Devices",
			"disabled": false,
		},
	})
	if err != nil {
		p.host.Log("SaveGlobalSettings warning: " + err.Error())
	}
}

func (p *Plugin) upsertSlotLocked(ev ActionEvent) *slotState {
	settingsCopy := make(map[string]any, len(ev.Settings))
	maps.Copy(settingsCopy, ev.Settings)
	slot, ok := p.slots[ev.Context]
	if !ok {
		slot = &slotState{
			ctxID:      ev.Context,
			actionUUID: ev.ActionUUID,
			controller: ev.Controller,
			settings:   settingsCopy,
		}
		p.slots[ev.Context] = slot
		return slot
	}
	if ev.ActionUUID != "" {
		slot.actionUUID = ev.ActionUUID
	}
	if ev.Controller != "" {
		slot.controller = ev.Controller
	}
	if ev.Settings != nil {
		slot.settings = settingsCopy
	}
	return slot
}

func (p *Plugin) reconcilePollTimerLocked() {
	if len(p.slots) == 0 {
		if p.armedPollMs != 0 {
			p.armedPollMs = 0
			_ = p.host.SetTimer(timerPollState, "", 0)
		}
		return
	}
	wantMs := p.pollIntervalMs
	if wantMs < 1000 {
		wantMs = defaultPollSec * 1000
	}
	if p.armedPollMs != wantMs {
		p.armedPollMs = wantMs
		if err := p.host.SetTimer(timerPollState, "", wantMs); err != nil {
			p.host.Log("SetTimer warning: " + err.Error())
		}
	}
}

func (p *Plugin) hasDeviceSlotLocked() bool {
	for _, s := range p.slots {
		if s.actionUUID == ActionSwitchDevice || s.actionUUID == ActionCameraResolution {
			return true
		}
	}
	return false
}

func (p *Plugin) ensureFreshStateLocked() (BroadcastState, error) {
	if p.lastState != nil && p.host.Now().Sub(p.lastStateAt) <= freshStateMaxAge {
		return *p.lastState, nil
	}
	port := p.currentPortLocked()
	state, err := p.client.GetBroadcastState(port, "all")
	if err != nil {
		if discPort, discState, derr := p.client.DiscoverPort(p.configuredPort); derr == nil {
			p.activePort = discPort
			p.online = true
			p.lastErr = ""
			p.lastState = &discState
			p.lastStateAt = p.host.Now()
			return discState, nil
		}
		p.online = false
		p.lastErr = err.Error()
		return BroadcastState{}, err
	}
	p.online = true
	p.lastErr = ""
	p.lastState = &state
	p.lastStateAt = p.host.Now()
	return state, nil
}

func (p *Plugin) applyEffectsLocked(changes []EffectChange) (SetEffectsResult, error) {
	port := p.currentPortLocked()
	res, err := p.client.SetEffects(port, changes)
	if err != nil {
		if discPort, _, derr := p.client.DiscoverPort(p.configuredPort); derr == nil && discPort != port {
			p.activePort = discPort
			res, err = p.client.SetEffects(discPort, changes)
		}
	}
	if err != nil {
		p.online = false
		p.lastErr = err.Error()
		return SetEffectsResult{}, err
	}
	p.online = true
	p.lastErr = ""
	stateCopy := res.State
	p.lastState = &stateCopy
	p.lastStateAt = p.host.Now()
	return res, nil
}

func (p *Plugin) handleKeyDownLocked(slot *slotState) {
	switch slot.actionUUID {
	case ActionMicVoiceMode:
		p.handleMicVoiceModeLocked(slot)
	case ActionToggleEffect:
		p.handleToggleEffectLocked(slot)
	case ActionEffectDial:
		p.handleEffectDialPressLocked(slot)
	case ActionBackgroundMode:
		p.handleBackgroundModeLocked(slot)
	case ActionEffectPreset:
		p.handleEffectPresetLocked(slot)
	case ActionSwitchDevice:
		p.handleSwitchDeviceLocked(slot)
	case ActionCameraResolution:
		p.handleCameraResolutionLocked(slot)
	}
}

func (p *Plugin) handleMicVoiceModeLocked(slot *slotState) {
	actionMode := settingString(slot.settings, "actionMode")
	if actionMode == "" {
		actionMode = "toggle"
	}
	micProfile := settingString(slot.settings, "micProfile")
	if micProfile == "" {
		micProfile = "default"
	}
	includeEcho := settingBool(slot.settings, "includeRoomEcho", true)

	target := actionMode
	if target == "toggle" {
		state, err := p.ensureFreshStateLocked()
		if err != nil {
			p.reportSlotErrorLocked(slot, "Offline", err)
			return
		}
		if st, ok := state.effect("studio_voice"); ok && st.Enabled {
			target = "noise_echo"
		} else {
			target = "studio_voice"
		}
	}

	var changes []EffectChange
	switch target {
	case "studio_voice":
		changes = append(changes, EffectChange{EffectID: "noise_removal", Enabled: false})
		if includeEcho {
			changes = append(changes, EffectChange{EffectID: "room_echo_removal", Enabled: false})
		}
		changes = append(changes, EffectChange{
			EffectID: "studio_voice",
			Enabled:  true,
			Params:   map[string]any{"micProfile": micProfile},
		})
	case "noise_echo":
		changes = append(changes, EffectChange{EffectID: "studio_voice", Enabled: false})
		noiseCh := EffectChange{EffectID: "noise_removal", Enabled: true}
		if v, ok := settingPercent01(slot.settings, "noiseStrength"); ok {
			noiseCh.Params = map[string]any{"strength": v}
		}
		changes = append(changes, noiseCh)
		if includeEcho {
			echoCh := EffectChange{EffectID: "room_echo_removal", Enabled: true}
			if v, ok := settingPercent01(slot.settings, "echoStrength"); ok {
				echoCh.Params = map[string]any{"strength": v}
			}
			changes = append(changes, echoCh)
		}
	case "off":
		changes = append(changes,
			EffectChange{EffectID: "studio_voice", Enabled: false},
			EffectChange{EffectID: "noise_removal", Enabled: false},
		)
		if includeEcho {
			changes = append(changes, EffectChange{EffectID: "room_echo_removal", Enabled: false})
		}
	default:
		p.reportSlotErrorLocked(slot, "Bad Mode", fmt.Errorf("unknown actionMode %q", actionMode))
		return
	}

	res, err := p.applyEffectsLocked(changes)
	if err != nil {
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	if err := checkEffectsResult(res); err != nil {
		p.reportSlotErrorLocked(slot, "Failed", err)
		return
	}
	p.renderAllSlotsLocked(slot.ctxID)
}

func (p *Plugin) handleToggleEffectLocked(slot *slotState) {
	effectID := settingString(slot.settings, "effectId")
	if effectID == "" {
		effectID = "noise_removal"
	}
	meta, ok := effectRegistry[effectID]
	if !ok {
		p.reportSlotErrorLocked(slot, "Unknown FX", fmt.Errorf("unknown effectId %q", effectID))
		return
	}
	mode := settingString(slot.settings, "mode")
	if mode == "" {
		mode = "toggle"
	}

	var enable bool
	switch mode {
	case "on":
		enable = true
	case "off":
		enable = false
	default:
		state, err := p.ensureFreshStateLocked()
		if err != nil {
			p.reportSlotErrorLocked(slot, "Offline", err)
			return
		}
		cur, _ := state.effect(effectID)
		enable = !cur.Enabled
	}

	var changes []EffectChange
	if enable {
		if settingBool(slot.settings, "autoResolveConflicts", true) {
			for _, conflictID := range meta.conflicts {
				changes = append(changes, EffectChange{
					EffectID: conflictID,
					Enabled:  false,
				})
			}
		}
		ch := EffectChange{
			EffectID: effectID,
			Enabled:  true,
			Params:   buildEffectParams(effectID, meta, slot.settings),
		}
		changes = append(changes, ch)
	} else {
		changes = append(changes, EffectChange{
			EffectID: effectID,
			Enabled:  false,
		})
	}

	res, err := p.applyEffectsLocked(changes)
	if err != nil {
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	if err := checkEffectsResult(res); err != nil {
		p.reportSlotErrorLocked(slot, "Failed", err)
		return
	}
	p.renderAllSlotsLocked(slot.ctxID)
}

func (p *Plugin) handleEffectDialPressLocked(slot *slotState) {
	effectID := settingString(slot.settings, "effectId")
	if effectID == "" {
		effectID = "noise_removal"
	}
	meta, ok := effectRegistry[effectID]
	if !ok {
		p.reportSlotErrorLocked(slot, "Unknown FX", fmt.Errorf("unknown effectId %q", effectID))
		return
	}

	state, err := p.ensureFreshStateLocked()
	if err != nil {
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	cur, _ := state.effect(effectID)
	enable := !cur.Enabled

	var changes []EffectChange
	if enable {
		for _, conflictID := range meta.conflicts {
			changes = append(changes, EffectChange{EffectID: conflictID, Enabled: false})
		}
	}
	changes = append(changes, EffectChange{EffectID: effectID, Enabled: enable})

	res, err := p.applyEffectsLocked(changes)
	if err != nil {
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	if err := checkEffectsResult(res); err != nil {
		p.reportSlotErrorLocked(slot, "Failed", err)
		return
	}
	p.renderAllSlotsLocked(slot.ctxID)
}

func (p *Plugin) handleEffectDialRotateLocked(slot *slotState, ticks int) {
	if ticks == 0 {
		return
	}
	effectID := settingString(slot.settings, "effectId")
	if effectID == "" {
		effectID = "noise_removal"
	}
	meta, ok := effectRegistry[effectID]
	if !ok || meta.paramKey == "" {
		p.reportSlotErrorLocked(slot, "No Dial FX", fmt.Errorf("effect %q is not continuous", effectID))
		return
	}

	stepPct, ok := settingFloat(slot.settings, "stepPercent")
	if !ok || stepPct <= 0 {
		stepPct = 5
	}
	stepPct = min(50, stepPct)

	var state BroadcastState
	if p.lastState != nil {
		state = *p.lastState
	} else {
		var err error
		state, err = p.ensureFreshStateLocked()
		if err != nil {
			p.reportSlotErrorLocked(slot, "Offline", err)
			return
		}
	}

	cur, _ := state.effect(effectID)
	curVal, hasVal := cur.continuousValue(meta.paramKey)
	if !hasVal {
		curVal = 0.5
	}
	nextVal := clamp01(round2(curVal + float64(ticks)*(stepPct/100.0)))

	autoEnable := settingBool(slot.settings, "autoEnableOnRotate", true)
	nextEnabled := cur.Enabled
	if autoEnable && nextVal > 0 {
		nextEnabled = true
	}

	if !nextEnabled {
		// Broadcast schema forbids params when enabled=false; render current state cleanly.
		p.renderSlotLocked(slot, "")
		return
	}

	var changes []EffectChange
	for _, conflictID := range meta.conflicts {
		changes = append(changes, EffectChange{EffectID: conflictID, Enabled: false})
	}
	changes = append(changes, EffectChange{
		EffectID: effectID,
		Enabled:  true,
		Params:   map[string]any{meta.paramKey: nextVal},
	})

	res, err := p.applyEffectsLocked(changes)
	if err != nil {
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	if err := checkEffectsResult(res); err != nil {
		p.reportSlotErrorLocked(slot, "Failed", err)
		return
	}
	p.renderAllSlotsLocked("")
}

func (p *Plugin) handleBackgroundModeLocked(slot *slotState) {
	targetMode := settingString(slot.settings, "targetMode")
	if targetMode == "" {
		targetMode = "toggle_blur"
	}

	if targetMode == "toggle_blur" || targetMode == "cycle" {
		state, err := p.ensureFreshStateLocked()
		if err != nil {
			p.reportSlotErrorLocked(slot, "Offline", err)
			return
		}
		active := activeBackgroundMode(state)
		if targetMode == "toggle_blur" {
			if active == "background_blur" {
				targetMode = "off"
			} else {
				targetMode = "background_blur"
			}
		} else {
			switch active {
			case "off":
				targetMode = "background_blur"
			case "background_blur":
				targetMode = "background_remove"
			case "background_remove":
				if settingString(slot.settings, "imagePath") != "" {
					targetMode = "background_replace"
				} else {
					targetMode = "off"
				}
			default:
				targetMode = "off"
			}
		}
	}

	var changes []EffectChange
	switch targetMode {
	case "off":
		changes = []EffectChange{
			{EffectID: "background_blur", Enabled: false},
			{EffectID: "background_remove", Enabled: false},
			{EffectID: "background_replace", Enabled: false},
		}
	case "background_blur":
		params := map[string]any{}
		if v, ok := settingPercent01(slot.settings, "blurStrength"); ok {
			params["strength"] = v
		}
		if q := settingString(slot.settings, "blurQuality"); q != "" {
			params["mode"] = q
		}
		changes = []EffectChange{
			{EffectID: "background_remove", Enabled: false},
			{EffectID: "background_replace", Enabled: false},
			{EffectID: "background_blur", Enabled: true, Params: params},
		}
	case "background_remove":
		changes = []EffectChange{
			{EffectID: "background_blur", Enabled: false},
			{EffectID: "background_replace", Enabled: false},
			{EffectID: "background_remove", Enabled: true},
		}
	case "background_replace":
		var params map[string]any
		if img := settingString(slot.settings, "imagePath"); img != "" {
			params = map[string]any{"imagePath": img}
		}
		changes = []EffectChange{
			{EffectID: "background_blur", Enabled: false},
			{EffectID: "background_remove", Enabled: false},
			{EffectID: "background_replace", Enabled: true, Params: params},
		}
	default:
		p.reportSlotErrorLocked(slot, "Bad Mode", fmt.Errorf("unknown targetMode %q", targetMode))
		return
	}

	res, err := p.applyEffectsLocked(changes)
	if err != nil {
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	if err := checkEffectsResult(res); err != nil {
		p.reportSlotErrorLocked(slot, "Failed", err)
		return
	}
	p.renderAllSlotsLocked(slot.ctxID)
}

func (p *Plugin) handleEffectPresetLocked(slot *slotState) {
	presetType := settingString(slot.settings, "presetType")
	if presetType == "" {
		presetType = "custom"
	}

	if presetType == "restore_previous_live" {
		res, err := p.client.RestorePreviousLive(p.currentPortLocked())
		if err != nil {
			p.reportSlotErrorLocked(slot, "Offline", err)
			return
		}
		p.online = true
		p.lastErr = ""
		stateCopy := res.State
		p.lastState = &stateCopy
		p.lastStateAt = p.host.Now()
		p.renderAllSlotsLocked(slot.ctxID)
		return
	}

	var changes []EffectChange
	switch presetType {
	case "all_off":
		changes = sectionDisableChanges("all")
	case "mic_off":
		changes = sectionDisableChanges("microphone")
	case "camera_off":
		changes = sectionDisableChanges("camera")
	case "custom":
		raw := strings.TrimSpace(settingString(slot.settings, "effectsJson"))
		if raw == "" {
			p.reportSlotErrorLocked(slot, "Empty JSON", errors.New("effectsJson is empty"))
			return
		}
		if err := json.Unmarshal([]byte(raw), &changes); err != nil {
			p.reportSlotErrorLocked(slot, "Bad JSON", err)
			return
		}
		if len(changes) == 0 {
			p.reportSlotErrorLocked(slot, "Empty Batch", errors.New("effectsJson contains no effects"))
			return
		}
	default:
		p.reportSlotErrorLocked(slot, "Bad Preset", fmt.Errorf("unknown presetType %q", presetType))
		return
	}

	res, err := p.applyEffectsLocked(changes)
	if err != nil {
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	if err := checkEffectsResult(res); err != nil {
		p.reportSlotErrorLocked(slot, "Failed", err)
		return
	}
	p.renderAllSlotsLocked(slot.ctxID)
}

func (p *Plugin) handleSwitchDeviceLocked(slot *slotState) {
	kind, deviceID := resolveTargetDevice(slot.settings)
	if kind == "" || deviceID == "" {
		p.reportSlotErrorLocked(slot, "No Device", errors.New("no target device selected"))
		return
	}

	width, _ := settingInt(slot.settings, "width")
	height, _ := settingInt(slot.settings, "height")
	fps, _ := settingInt(slot.settings, "frameRate")

	res, err := p.client.SetActiveDevice(p.currentPortLocked(), kind, deviceID, width, height, fps)
	if err != nil {
		p.online = false
		p.lastErr = err.Error()
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	if !res.Success {
		msg := res.Message
		if msg == "" {
			msg = "device switch failed"
		}
		p.reportSlotErrorLocked(slot, "Failed", errors.New(msg))
		return
	}

	p.online = true
	p.lastErr = ""
	if p.lastDevices != nil {
		p.lastDevices.markActive(kind, deviceID, res.Resolution)
	}
	p.renderAllSlotsLocked(slot.ctxID)
}

func (p *Plugin) handleCameraResolutionLocked(slot *slotState) {
	w, h, fps, err := resolveTargetResolution(slot.settings)
	if err != nil {
		p.reportSlotErrorLocked(slot, "Bad Res", err)
		return
	}

	if p.lastDevices == nil {
		if err := p.refreshDevicesLocked(); err != nil {
			p.reportSlotErrorLocked(slot, "Offline", err)
			return
		}
	}

	activeCam := p.lastDevices.activeCamera()
	if activeCam == nil {
		p.reportSlotErrorLocked(slot, "No Camera", errors.New("no active NVIDIA Broadcast camera found"))
		return
	}

	res, err := p.client.SetCameraResolution(p.currentPortLocked(), activeCam.ID, w, h, fps)
	if err != nil {
		p.online = false
		p.lastErr = err.Error()
		p.reportSlotErrorLocked(slot, "Offline", err)
		return
	}
	if !res.Success {
		msg := res.Message
		if msg == "" {
			msg = "resolution change failed"
		}
		p.reportSlotErrorLocked(slot, "Failed", errors.New(msg))
		return
	}

	p.online = true
	p.lastErr = ""
	if res.Resolution != nil {
		activeCam.CurrentResolution = res.Resolution
	} else {
		activeCam.CurrentResolution = &CameraResolution{Width: w, Height: h, FrameRate: fps}
	}
	p.renderAllSlotsLocked(slot.ctxID)
}

func (p *Plugin) renderAllSlotsLocked(flashOKCtx string) {
	for _, slot := range p.slots {
		flash := ""
		if flashOKCtx != "" && slot.ctxID == flashOKCtx {
			flash = "ok"
		}
		p.renderSlotLocked(slot, flash)
	}
}

func (p *Plugin) renderSlotLocked(slot *slotState, flash string) {
	if !p.online && p.lastState == nil {
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Offline"),
			Color:           new(colorOffline),
			BackgroundColor: new(""),
			State:           new(0),
			Flash:           flash,
		})
		return
	}

	switch slot.actionUUID {
	case ActionMicVoiceMode:
		p.renderMicVoiceModeLocked(slot, flash)
	case ActionToggleEffect:
		p.renderToggleEffectLocked(slot, flash)
	case ActionEffectDial:
		p.renderEffectDialLocked(slot, flash)
	case ActionBackgroundMode:
		p.renderBackgroundModeLocked(slot, flash)
	case ActionEffectPreset:
		p.renderEffectPresetLocked(slot, flash)
	case ActionSwitchDevice:
		p.renderSwitchDeviceLocked(slot, flash)
	case ActionCameraResolution:
		p.renderCameraResolutionLocked(slot, flash)
	}
}

func (p *Plugin) renderMicVoiceModeLocked(slot *slotState, flash string) {
	if !p.online {
		p.renderOfflineSlotLocked(slot, flash)
		return
	}
	state := p.lastState
	if state == nil {
		p.renderOfflineSlotLocked(slot, flash)
		return
	}
	studio, _ := state.effect("studio_voice")
	noise, _ := state.effect("noise_removal")
	echo, _ := state.effect("room_echo_removal")

	switch {
	case studio.Enabled:
		sub := "Studio"
		if studio.MicProfile != "" && studio.MicProfile != "default" {
			sub = "Studio (" + titleCaseWord(studio.MicProfile) + ")"
		}
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new(sub),
			Color:           new(colorStudio),
			BackgroundColor: new(colorStudioBg),
			State:           new(1),
			Flash:           flash,
		})
	case noise.Enabled && echo.Enabled:
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Noise + Echo"),
			Color:           new(colorActive),
			BackgroundColor: new(colorActiveBg),
			State:           new(1),
			Flash:           flash,
		})
	case noise.Enabled:
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Noise Only"),
			Color:           new(colorActive),
			BackgroundColor: new(colorActiveBg),
			State:           new(1),
			Flash:           flash,
		})
	case echo.Enabled:
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Echo Only"),
			Color:           new(colorActive),
			BackgroundColor: new(colorActiveBg),
			State:           new(1),
			Flash:           flash,
		})
	default:
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Mic FX Off"),
			Color:           new(colorInactive),
			BackgroundColor: new(""),
			State:           new(0),
			Flash:           flash,
		})
	}
}

func (p *Plugin) renderToggleEffectLocked(slot *slotState, flash string) {
	if !p.online || p.lastState == nil {
		p.renderOfflineSlotLocked(slot, flash)
		return
	}
	effectID := settingString(slot.settings, "effectId")
	if effectID == "" {
		effectID = "noise_removal"
	}
	meta, ok := effectRegistry[effectID]
	if !ok {
		return
	}
	st, _ := p.lastState.effect(effectID)
	if st.Enabled {
		sub := "ON"
		if meta.paramKey != "" {
			if v, has := st.continuousValue(meta.paramKey); has {
				sub = fmt.Sprintf("%d%%", int(math.Round(v*100)))
			}
		} else if effectID == "studio_voice" && st.MicProfile != "" {
			sub = titleCaseWord(st.MicProfile)
		}
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new(sub),
			Color:           new(colorActive),
			BackgroundColor: new(colorActiveBg),
			State:           new(1),
			Flash:           flash,
		})
		return
	}
	p.host.UpdateVisual(slot.ctxID, VisualPatch{
		Subtitle:        new("OFF"),
		Color:           new(colorInactive),
		BackgroundColor: new(""),
		State:           new(0),
		Flash:           flash,
	})
}

func (p *Plugin) renderEffectDialLocked(slot *slotState, flash string) {
	effectID := settingString(slot.settings, "effectId")
	if effectID == "" {
		effectID = "noise_removal"
	}
	meta := effectRegistry[effectID]
	label := meta.label
	if label == "" {
		label = "Effect"
	}

	if !p.online || p.lastState == nil {
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Offline"),
			Color:           new(colorOffline),
			BackgroundColor: new(""),
			State:           new(0),
			Feedback: map[string]any{
				"label": label,
				"value": "Offline",
			},
			Flash: flash,
		})
		return
	}

	st, _ := p.lastState.effect(effectID)
	pct := 0
	if meta.paramKey != "" {
		if v, has := st.continuousValue(meta.paramKey); has {
			pct = int(math.Round(clamp01(v) * 100))
		}
	}
	valueText := fmt.Sprintf("%d%%", pct)
	if !st.Enabled {
		valueText = fmt.Sprintf("OFF (%d%%)", pct)
	}
	sub := valueText
	col := colorInactive
	bg := ""
	stInt := 0
	if st.Enabled {
		sub = fmt.Sprintf("%d%%", pct)
		col = colorActive
		bg = colorActiveBg
		stInt = 1
	}

	p.host.UpdateVisual(slot.ctxID, VisualPatch{
		Subtitle:        new(sub),
		Color:           new(col),
		BackgroundColor: new(bg),
		State:           new(stInt),
		Feedback: map[string]any{
			"label":     label,
			"value":     valueText,
			"indicator": map[string]any{"value": pct},
		},
		Flash: flash,
	})
}

func (p *Plugin) renderBackgroundModeLocked(slot *slotState, flash string) {
	if !p.online || p.lastState == nil {
		p.renderOfflineSlotLocked(slot, flash)
		return
	}
	active := activeBackgroundMode(*p.lastState)
	switch active {
	case "background_blur":
		sub := "Blur"
		if st, ok := p.lastState.effect("background_blur"); ok && st.Strength != nil {
			sub = fmt.Sprintf("Blur %d%%", int(math.Round(*st.Strength*100)))
		}
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new(sub),
			Color:           new(colorActive),
			BackgroundColor: new(colorActiveBg),
			State:           new(1),
			Flash:           flash,
		})
	case "background_remove":
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Remove"),
			Color:           new(colorActive),
			BackgroundColor: new(colorActiveBg),
			State:           new(1),
			Flash:           flash,
		})
	case "background_replace":
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Replace"),
			Color:           new(colorActive),
			BackgroundColor: new(colorActiveBg),
			State:           new(1),
			Flash:           flash,
		})
	default:
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Off"),
			Color:           new(colorInactive),
			BackgroundColor: new(""),
			State:           new(0),
			Flash:           flash,
		})
	}
}

func (p *Plugin) renderEffectPresetLocked(slot *slotState, flash string) {
	if !p.online {
		p.renderOfflineSlotLocked(slot, flash)
		return
	}
	presetType := settingString(slot.settings, "presetType")
	sub := "Ready"
	switch presetType {
	case "all_off":
		sub = "All Off"
	case "mic_off":
		sub = "Mic Off"
	case "camera_off":
		sub = "Cam Off"
	case "restore_previous_live":
		sub = "Restore"
	}
	p.host.UpdateVisual(slot.ctxID, VisualPatch{
		Subtitle:        new(sub),
		Color:           new(colorNvidia),
		BackgroundColor: new(""),
		State:           new(0),
		Flash:           flash,
	})
}

func (p *Plugin) renderSwitchDeviceLocked(slot *slotState, flash string) {
	if !p.online {
		p.renderOfflineSlotLocked(slot, flash)
		return
	}
	kind, deviceID := resolveTargetDevice(slot.settings)
	if kind == "" || deviceID == "" {
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Unset"),
			Color:           new(colorInactive),
			BackgroundColor: new(""),
			State:           new(0),
			Flash:           flash,
		})
		return
	}
	if p.lastDevices != nil && p.lastDevices.isActive(kind, deviceID) {
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Active"),
			Color:           new(colorActive),
			BackgroundColor: new(colorActiveBg),
			State:           new(1),
			Flash:           flash,
		})
		return
	}
	p.host.UpdateVisual(slot.ctxID, VisualPatch{
		Subtitle:        new("Switch"),
		Color:           new(colorInactive),
		BackgroundColor: new(""),
		State:           new(0),
		Flash:           flash,
	})
}

func (p *Plugin) renderCameraResolutionLocked(slot *slotState, flash string) {
	if !p.online {
		p.renderOfflineSlotLocked(slot, flash)
		return
	}
	w, h, fps, err := resolveTargetResolution(slot.settings)
	if err != nil {
		p.host.UpdateVisual(slot.ctxID, VisualPatch{
			Subtitle:        new("Bad Res"),
			Color:           new(colorError),
			BackgroundColor: new(""),
			State:           new(0),
			Flash:           flash,
		})
		return
	}
	targetSub := formatResLabel(w, h, fps)
	if p.lastDevices != nil {
		if cam := p.lastDevices.activeCamera(); cam != nil && cam.CurrentResolution != nil {
			cr := cam.CurrentResolution
			if cr.Width == w && cr.Height == h && (fps == 0 || cr.FrameRate == fps) {
				p.host.UpdateVisual(slot.ctxID, VisualPatch{
					Subtitle:        new(targetSub),
					Color:           new(colorActive),
					BackgroundColor: new(colorActiveBg),
					State:           new(1),
					Flash:           flash,
				})
				return
			}
		}
	}
	p.host.UpdateVisual(slot.ctxID, VisualPatch{
		Subtitle:        new(targetSub),
		Color:           new(colorInactive),
		BackgroundColor: new(""),
		State:           new(0),
		Flash:           flash,
	})
}

func (p *Plugin) renderOfflineSlotLocked(slot *slotState, flash string) {
	p.host.UpdateVisual(slot.ctxID, VisualPatch{
		Subtitle:        new("Offline"),
		Color:           new(colorOffline),
		BackgroundColor: new(""),
		State:           new(0),
		Flash:           flash,
	})
}

func (p *Plugin) reportSlotErrorLocked(slot *slotState, shortLabel string, err error) {
	if err != nil {
		p.host.Log(fmt.Sprintf("NVIDIA Broadcast [%s] error: %v", slot.actionUUID, err))
	}
	p.host.UpdateVisual(slot.ctxID, VisualPatch{
		Subtitle: new(shortLabel),
		Color:    new(colorError),
		Flash:    "alert",
	})
}

func (s BroadcastState) effect(effectID string) (EffectState, bool) {
	meta, ok := effectRegistry[effectID]
	if !ok {
		return EffectState{}, false
	}
	switch meta.section {
	case "camera":
		st, found := s.Camera[effectID]
		return st, found
	case "microphone":
		st, found := s.Microphone[effectID]
		return st, found
	case "speaker":
		st, found := s.Speaker[effectID]
		return st, found
	default:
		return EffectState{}, false
	}
}

func (e EffectState) continuousValue(paramKey string) (float64, bool) {
	switch paramKey {
	case "strength":
		if e.Strength != nil {
			return *e.Strength, true
		}
	case "zoom":
		if e.Zoom != nil {
			return *e.Zoom, true
		}
	case "warmth":
		if e.Warmth != nil {
			return *e.Warmth, true
		}
	}
	return 0, false
}

func (d *DeviceList) activeCamera() *CameraDevice {
	if d == nil {
		return nil
	}
	for i := range d.Cameras {
		if d.Cameras[i].Active {
			return &d.Cameras[i]
		}
	}
	return nil
}

func (d *DeviceList) isActive(kind, deviceID string) bool {
	if d == nil {
		return false
	}
	switch kind {
	case "camera":
		for _, c := range d.Cameras {
			if c.ID == deviceID {
				return c.Active
			}
		}
	case "microphone":
		for _, m := range d.Microphones {
			if m.ID == deviceID {
				return m.Active
			}
		}
	case "speaker":
		for _, s := range d.Speakers {
			if s.ID == deviceID {
				return s.Active
			}
		}
	}
	return false
}

func (d *DeviceList) markActive(kind, deviceID string, res *CameraResolution) {
	if d == nil {
		return
	}
	switch kind {
	case "camera":
		for i := range d.Cameras {
			d.Cameras[i].Active = d.Cameras[i].ID == deviceID
			if d.Cameras[i].Active && res != nil {
				d.Cameras[i].CurrentResolution = res
			}
		}
	case "microphone":
		for i := range d.Microphones {
			d.Microphones[i].Active = d.Microphones[i].ID == deviceID
		}
	case "speaker":
		for i := range d.Speakers {
			d.Speakers[i].Active = d.Speakers[i].ID == deviceID
		}
	}
}

func buildEffectParams(effectID string, meta effectMeta, settings map[string]any) map[string]any {
	params := map[string]any{}

	if meta.paramKey != "" {
		if v, ok := settingPercent01(settings, "strength"); ok {
			params[meta.paramKey] = v
		}
	}

	switch effectID {
	case "background_blur":
		if q := settingString(settings, "qualityMode"); q != "" {
			params["mode"] = q
		}
	case "background_replace":
		if img := settingString(settings, "imagePath"); img != "" {
			params["imagePath"] = img
		}
	case "vignette":
		switch settingString(settings, "faceTracking") {
		case "true":
			params["faceTracking"] = true
		case "false":
			params["faceTracking"] = false
		}
	case "video_super_resolution":
		if w, ok := settingInt(settings, "outputWidth"); ok && w > 0 {
			params["outputWidth"] = w
		}
		if h, ok := settingInt(settings, "outputHeight"); ok && h > 0 {
			params["outputHeight"] = h
		}
		if q := settingString(settings, "qualityMode"); q != "" {
			params["mode"] = q
		}
	case "video_frame_generation":
		if mult, ok := settingInt(settings, "fgMultiplier"); ok && (mult == 2 || mult == 4) {
			params["multiplier"] = mult
		}
		if model := settingString(settings, "fgModel"); model != "" {
			params["model"] = model
		}
	case "studio_voice":
		if prof := settingString(settings, "micProfile"); prof != "" {
			params["micProfile"] = prof
		}
	}

	if len(params) == 0 {
		return nil
	}
	return params
}

func activeBackgroundMode(state BroadcastState) string {
	if st, ok := state.effect("background_blur"); ok && st.Enabled {
		return "background_blur"
	}
	if st, ok := state.effect("background_remove"); ok && st.Enabled {
		return "background_remove"
	}
	if st, ok := state.effect("background_replace"); ok && st.Enabled {
		return "background_replace"
	}
	return "off"
}

func sectionDisableChanges(section string) []EffectChange {
	order := []string{
		"noise_removal", "room_echo_removal", "studio_voice",
		"speaker_noise_removal", "speaker_echo_removal",
		"background_blur", "background_replace", "background_remove",
		"auto_frame", "eye_contact", "virtual_key_light", "vignette",
		"video_noise_removal", "video_super_resolution", "video_frame_generation",
	}
	var out []EffectChange
	for _, id := range order {
		meta := effectRegistry[id]
		if section == "all" || meta.section == section {
			out = append(out, EffectChange{EffectID: id, Enabled: false})
		}
	}
	return out
}

func resolveTargetDevice(settings map[string]any) (string, string) {
	customKind := settingString(settings, "customKind")
	customID := settingString(settings, "customDeviceId")
	if customKind != "" && customID != "" {
		return customKind, customID
	}
	raw := settingString(settings, "device")
	if kind, id, ok := strings.Cut(raw, "||"); ok {
		if customKind != "" {
			kind = customKind
		}
		if customID != "" {
			id = customID
		}
		return strings.TrimSpace(kind), strings.TrimSpace(id)
	}
	return "", ""
}

func resolveTargetResolution(settings map[string]any) (int, int, int, error) {
	preset := settingString(settings, "preset")
	if preset == "" {
		preset = "1920x1080@60"
	}
	if preset == "custom" {
		w, okW := settingInt(settings, "width")
		h, okH := settingInt(settings, "height")
		fps, _ := settingInt(settings, "frameRate")
		if !okW || !okH || w <= 0 || h <= 0 {
			return 0, 0, 0, errors.New("custom resolution requires positive width and height")
		}
		return w, h, fps, nil
	}

	dims, fpsStr, hasFPS := strings.Cut(preset, "@")
	wStr, hStr, hasX := strings.Cut(dims, "x")
	if !hasX {
		return 0, 0, 0, fmt.Errorf("invalid preset %q", preset)
	}
	w, errW := strconv.Atoi(strings.TrimSpace(wStr))
	h, errH := strconv.Atoi(strings.TrimSpace(hStr))
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return 0, 0, 0, fmt.Errorf("invalid preset dimensions %q", preset)
	}
	fps := 0
	if hasFPS && strings.TrimSpace(fpsStr) != "" {
		parsedFPS, errF := strconv.Atoi(strings.TrimSpace(fpsStr))
		if errF != nil || parsedFPS < 0 {
			return 0, 0, 0, fmt.Errorf("invalid preset fps %q", preset)
		}
		fps = parsedFPS
	}
	return w, h, fps, nil
}

func formatResLabel(w, h, fps int) string {
	base := fmt.Sprintf("%dx%d", w, h)
	switch {
	case w == 1920 && h == 1080:
		base = "1080p"
	case w == 1280 && h == 720:
		base = "720p"
	case w == 640 && h == 480:
		base = "480p"
	case w == 3840 && h == 2160:
		base = "4K"
	}
	if fps > 0 {
		return fmt.Sprintf("%s %d", base, fps)
	}
	return base
}

func checkEffectsResult(res SetEffectsResult) error {
	if res.Success {
		return nil
	}
	if len(res.Failed) > 0 {
		f := res.Failed[0]
		return fmt.Errorf("%s failed: %s", f.EffectID, f.Reason)
	}
	if len(res.Skipped) > 0 {
		s := res.Skipped[0]
		return fmt.Errorf("%s skipped (conflicts with %s)", s.EffectID, strings.Join(s.ConflictsWith, ", "))
	}
	return errors.New("set_effects returned success=false")
}

func settingString(settings map[string]any, key string) string {
	if settings == nil {
		return ""
	}
	v, ok := settings[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return strings.TrimSpace(fmt.Sprint(v))
	}
	return strings.TrimSpace(s)
}

func settingBool(settings map[string]any, key string, def bool) bool {
	if settings == nil {
		return def
	}
	v, ok := settings[key]
	if !ok || v == nil {
		return def
	}
	switch b := v.(type) {
	case bool:
		return b
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(b))
		if err == nil {
			return parsed
		}
	}
	return def
}

func settingInt(settings map[string]any, key string) (int, bool) {
	f, ok := settingFloat(settings, key)
	if !ok {
		return 0, false
	}
	return int(math.Round(f)), true
}

func settingFloat(settings map[string]any, key string) (float64, bool) {
	if settings == nil {
		return 0, false
	}
	v, ok := settings[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func settingPercent01(settings map[string]any, key string) (float64, bool) {
	pct, ok := settingFloat(settings, key)
	if !ok {
		return 0, false
	}
	return clamp01(round2(pct / 100.0)), true
}

func clamp01(v float64) float64 {
	return max(0.0, min(1.0, v))
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func titleCaseWord(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
}
