package broadcast

import (
	"fmt"
	"strings"
)

const (
	// PluginUUID uniquely identifies the PoundControl NVIDIA Broadcast Wasm plugin.
	PluginUUID = "com.github.mrpoundsign.poundcontrol.nvidiabroadcast"

	ActionMicVoiceMode     = PluginUUID + ".mic-voice-mode"
	ActionToggleEffect     = PluginUUID + ".toggle-effect"
	ActionEffectDial       = PluginUUID + ".effect-dial"
	ActionBackgroundMode   = PluginUUID + ".background-mode"
	ActionEffectPreset     = PluginUUID + ".effect-preset"
	ActionSwitchDevice     = PluginUUID + ".switch-device"
	ActionCameraResolution = PluginUUID + ".camera-resolution"

	SettingConnectionStatus = "connectionStatus"
	SettingTestRefresh      = "testRefresh"
	SettingPort             = "port"
	SettingPollIntervalSec  = "pollIntervalSec"

	categoryBroadcast = "NVIDIA Broadcast"

	colorNvidia   = "#76B900"
	colorActive   = "#22C55E"
	colorActiveBg = "#14532D"
	colorStudio   = "#38BDF8"
	colorStudioBg = "#0C4A6E"
	colorInactive = "#27272A"
	colorOffline  = "#3F3F46"
	colorError    = "#DC2626"
)

// Manifest mirrors PoundControl's GuestManifest ABI.
type Manifest struct {
	UUID                 string         `json:"uuid"`
	Name                 string         `json:"name"`
	Version              string         `json:"version"`
	Author               string         `json:"author,omitempty"`
	Description          string         `json:"description,omitempty"`
	Icon                 string         `json:"icon,omitempty"`
	CategoryIcon         string         `json:"categoryIcon,omitempty"`
	Permissions          Permissions    `json:"permissions,omitzero"`
	GlobalSettingsSchema []SettingField `json:"globalSettingsSchema,omitempty"`
	Actions              []Action       `json:"actions"`
}

// Permissions declares allowed HTTP hosts for the Wasm sandbox.
type Permissions struct {
	AllowedHosts []string `json:"allowedHosts,omitempty"`
}

// Action describes a single NVIDIA Broadcast action exposed to PoundControl.
type Action struct {
	UUID           string         `json:"uuid"`
	Name           string         `json:"name"`
	Category       string         `json:"category,omitempty"`
	Tooltip        string         `json:"tooltip,omitempty"`
	Icon           string         `json:"icon,omitempty"`
	DefaultTitle   string         `json:"defaultTitle,omitempty"`
	DefaultColor   string         `json:"defaultColor,omitempty"`
	DefaultImage   string         `json:"defaultImage,omitempty"`
	HideTitle      bool           `json:"hideTitle,omitempty"`
	Controllers    []string       `json:"controllers,omitempty"`
	SettingsSchema []SettingField `json:"settingsSchema,omitempty"`
}

// SelectOption defines one labeled option for a select field.
type SelectOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// SettingField mirrors PoundControl's plugin.SettingField ABI.
type SettingField struct {
	Key            string         `json:"key"`
	Label          string         `json:"label"`
	Type           string         `json:"type"`
	Section        string         `json:"section,omitempty"`
	Default        any            `json:"default,omitempty"`
	Placeholder    string         `json:"placeholder,omitempty"`
	Help           string         `json:"help,omitempty"`
	Options        []SelectOption `json:"options,omitempty"`
	FileExtensions []string       `json:"fileExtensions,omitempty"`
	Required       bool           `json:"required,omitempty"`
}

// AllowedHosts returns the explicit loopback host:port entries for Broadcast 2.3+.
func AllowedHosts() []string {
	hosts := make([]string, 0, MaxPort-MinPort+1)
	for port := MinPort; port <= MaxPort; port++ {
		hosts = append(hosts, fmt.Sprintf("127.0.0.1:%d", port))
	}
	return hosts
}

// BuildManifest constructs the complete Wasm plugin manifest.
func BuildManifest(devices *DeviceList) Manifest {
	logo := IconPluginLogo()
	return Manifest{
		UUID:         PluginUUID,
		Name:         categoryBroadcast,
		Version:      PluginVersion,
		Author:       "mrpoundsign",
		Description:  "Control NVIDIA Broadcast 2.3+ AI audio/video effects, camera presets, and devices via its local gateway.",
		Icon:         logo,
		CategoryIcon: logo,
		Permissions: Permissions{
			AllowedHosts: AllowedHosts(),
		},
		GlobalSettingsSchema: []SettingField{
			{
				Key:     SettingConnectionStatus,
				Label:   "Connection Status",
				Type:    "info",
				Section: "General",
				Default: "Not connected — start NVIDIA Broadcast 2.3+ and click Test Connection & Refresh Devices",
			},
			{
				Key:     SettingTestRefresh,
				Label:   "Gateway & Hardware",
				Type:    "button",
				Section: "General",
				Default: map[string]any{
					"label":    "Test Connection & Refresh Devices",
					"disabled": false,
				},
			},
			{
				Key:         SettingPort,
				Label:       "Gateway Port",
				Type:        "number",
				Section:     "Advanced",
				Default:     DefaultPort,
				Placeholder: "18100 (auto-probes 18100–18109)",
				Help:        "Local loopback port used by NVIDIA Broadcast 2.3+ (default 18100; auto-probes 18100–18109 if unreachable).",
			},
			{
				Key:     SettingPollIntervalSec,
				Label:   "State Poll Interval (sec)",
				Type:    "number",
				Section: "Advanced",
				Default: 3,
				Help:    "Live state polling interval in seconds (1–60) while Broadcast tiles or dials are visible.",
			},
		},
		Actions: BuildActions(devices),
	}
}

// BuildActions builds all 7 NVIDIA Broadcast action descriptors, optionally hydrated with discovered devices.
func BuildActions(devices *DeviceList) []Action {
	return []Action{
		{
			UUID:         ActionMicVoiceMode,
			Name:         "Mic Voice Mode",
			Category:     categoryBroadcast,
			Tooltip:      "Toggle or switch between Studio Voice and Noise + Room Echo Removal in one tap",
			Icon:         IconMicVoiceMode(),
			DefaultTitle: "Voice Mode",
			DefaultColor: colorNvidia,
			Controllers:  []string{"Keypad"},
			SettingsSchema: []SettingField{
				{
					Key:     "actionMode",
					Label:   "Press Action",
					Type:    "select",
					Section: "General",
					Default: "toggle",
					Options: []SelectOption{
						{Label: "Toggle: Studio Voice ↔ Noise + Echo", Value: "toggle"},
						{Label: "Studio Voice", Value: "studio_voice"},
						{Label: "Noise + Echo Removal", Value: "noise_echo"},
						{Label: "All Mic Effects Off", Value: "off"},
					},
				},
				{
					Key:     "micProfile",
					Label:   "Studio Voice Profile",
					Type:    "select",
					Section: "General",
					Default: "default",
					Options: micProfileOptions(false),
				},
				{
					Key:     "includeRoomEcho",
					Label:   "Include Room Echo Removal",
					Type:    "bool",
					Section: "General",
					Default: true,
					Help:    "When enabled, Noise + Echo mode turns on Room Echo Removal alongside Noise Removal, and Studio Voice mode disables both.",
				},
				{
					Key:         "noiseStrength",
					Label:       "Noise Removal Strength (0–100)",
					Type:        "number",
					Section:     "Advanced",
					Placeholder: "0–100 (blank keeps current)",
				},
				{
					Key:         "echoStrength",
					Label:       "Room Echo Strength (0–100)",
					Type:        "number",
					Section:     "Advanced",
					Placeholder: "0–100 (blank keeps current)",
				},
			},
		},
		{
			UUID:         ActionToggleEffect,
			Name:         "Toggle Effect",
			Category:     categoryBroadcast,
			Tooltip:      "Toggle, enable, or disable any NVIDIA Broadcast camera, microphone, or speaker effect",
			Icon:         IconToggleEffect(),
			DefaultTitle: "Effect",
			DefaultColor: colorNvidia,
			Controllers:  []string{"Keypad"},
			SettingsSchema: []SettingField{
				{
					Key:     "effectId",
					Label:   "Effect",
					Type:    "select",
					Section: "General",
					Default: "noise_removal",
					Options: allEffectOptions(),
				},
				{
					Key:     "mode",
					Label:   "Press Behavior",
					Type:    "select",
					Section: "General",
					Default: "toggle",
					Options: []SelectOption{
						{Label: "Toggle", Value: "toggle"},
						{Label: "Enable (On)", Value: "on"},
						{Label: "Disable (Off)", Value: "off"},
					},
				},
				{
					Key:     "autoResolveConflicts",
					Label:   "Auto-disable conflicting effects",
					Type:    "bool",
					Section: "General",
					Default: true,
					Help:    "Automatically disables conflicting effects in the same batch (Blur/Replace/Remove, Noise Removal/Studio Voice).",
				},
				{
					Key:         "strength",
					Label:       "Strength / Zoom / Warmth (0–100)",
					Type:        "number",
					Section:     "Advanced",
					Placeholder: "0–100 (blank keeps current)",
				},
				{
					Key:     "qualityMode",
					Label:   "Quality Mode (Blur / Super Res)",
					Type:    "select",
					Section: "Advanced",
					Default: "",
					Options: []SelectOption{
						{Label: "Keep Current", Value: ""},
						{Label: "Performance", Value: "performance"},
						{Label: "Quality", Value: "quality"},
					},
				},
				{
					Key:     "micProfile",
					Label:   "Studio Voice Profile",
					Type:    "select",
					Section: "Advanced",
					Default: "",
					Options: micProfileOptions(true),
				},
				{
					Key:            "imagePath",
					Label:          "Background Image / Video (Replace)",
					Type:           "file",
					Section:        "Advanced",
					FileExtensions: []string{".png", ".jpg", ".jpeg", ".webp", ".bmp", ".mp4", ".mov", ".mkv", ".avi"},
				},
				{
					Key:     "faceTracking",
					Label:   "Face Tracking (Vignette)",
					Type:    "select",
					Section: "Advanced",
					Default: "",
					Options: []SelectOption{
						{Label: "Keep Current", Value: ""},
						{Label: "Enabled", Value: "true"},
						{Label: "Disabled", Value: "false"},
					},
				},
				{
					Key:         "outputWidth",
					Label:       "Super Resolution Width",
					Type:        "number",
					Section:     "Advanced",
					Placeholder: "e.g. 1920 (blank keeps current)",
				},
				{
					Key:         "outputHeight",
					Label:       "Super Resolution Height",
					Type:        "number",
					Section:     "Advanced",
					Placeholder: "e.g. 1080 (blank keeps current)",
				},
				{
					Key:     "fgMultiplier",
					Label:   "Frame Gen Multiplier",
					Type:    "select",
					Section: "Advanced",
					Default: "",
					Options: []SelectOption{
						{Label: "Keep Current", Value: ""},
						{Label: "2x", Value: "2"},
						{Label: "4x", Value: "4"},
					},
				},
				{
					Key:     "fgModel",
					Label:   "Frame Gen Model",
					Type:    "select",
					Section: "Advanced",
					Default: "",
					Options: []SelectOption{
						{Label: "Keep Current", Value: ""},
						{Label: "Performance", Value: "performance"},
						{Label: "Balanced", Value: "balanced"},
						{Label: "Quality", Value: "quality"},
					},
				},
			},
		},
		{
			UUID:         ActionEffectDial,
			Name:         "Effect Strength Dial",
			Category:     categoryBroadcast,
			Tooltip:      "Adjust continuous effect strength, zoom, or warmth with an encoder dial; press to toggle",
			Icon:         IconEffectDial(),
			DefaultTitle: "Strength",
			DefaultColor: colorNvidia,
			Controllers:  []string{"Encoder", "Keypad"},
			SettingsSchema: []SettingField{
				{
					Key:     "effectId",
					Label:   "Effect",
					Type:    "select",
					Section: "General",
					Default: "noise_removal",
					Options: continuousEffectOptions(),
				},
				{
					Key:     "stepPercent",
					Label:   "Step per Tick (%)",
					Type:    "number",
					Section: "General",
					Default: 5,
				},
				{
					Key:     "autoEnableOnRotate",
					Label:   "Auto-enable effect when rotated above 0%",
					Type:    "bool",
					Section: "General",
					Default: true,
				},
			},
		},
		{
			UUID:         ActionBackgroundMode,
			Name:         "Camera Background Mode",
			Category:     categoryBroadcast,
			Tooltip:      "Switch or cycle Camera Background Blur, Remove, Replace, and Off cleanly",
			Icon:         IconBackgroundMode(),
			DefaultTitle: "Background",
			DefaultColor: colorNvidia,
			Controllers:  []string{"Keypad"},
			SettingsSchema: []SettingField{
				{
					Key:     "targetMode",
					Label:   "Press Action",
					Type:    "select",
					Section: "General",
					Default: "toggle_blur",
					Options: []SelectOption{
						{Label: "Toggle: Blur ↔ Off", Value: "toggle_blur"},
						{Label: "Background Blur", Value: "background_blur"},
						{Label: "Background Remove", Value: "background_remove"},
						{Label: "Background Replace", Value: "background_replace"},
						{Label: "Background Off", Value: "off"},
						{Label: "Cycle (Off → Blur → Remove → Replace)", Value: "cycle"},
					},
				},
				{
					Key:         "blurStrength",
					Label:       "Blur Strength (0–100)",
					Type:        "number",
					Section:     "General",
					Placeholder: "0–100 (blank keeps current)",
				},
				{
					Key:            "imagePath",
					Label:          "Replace Image / Video",
					Type:           "file",
					Section:        "General",
					FileExtensions: []string{".png", ".jpg", ".jpeg", ".webp", ".bmp", ".mp4", ".mov", ".mkv", ".avi"},
				},
				{
					Key:     "blurQuality",
					Label:   "Blur Quality Mode",
					Type:    "select",
					Section: "Advanced",
					Default: "",
					Options: []SelectOption{
						{Label: "Keep Current", Value: ""},
						{Label: "Performance", Value: "performance"},
						{Label: "Quality", Value: "quality"},
					},
				},
			},
		},
		{
			UUID:         ActionEffectPreset,
			Name:         "Apply Effect Preset",
			Category:     categoryBroadcast,
			Tooltip:      "Apply a multi-effect JSON batch, disable a section, or restore previous live effects",
			Icon:         IconEffectPreset(),
			DefaultTitle: "Preset",
			DefaultColor: colorNvidia,
			Controllers:  []string{"Keypad"},
			SettingsSchema: []SettingField{
				{
					Key:     "presetType",
					Label:   "Preset Mode",
					Type:    "select",
					Section: "General",
					Default: "custom",
					Options: []SelectOption{
						{Label: "Custom JSON Batch", Value: "custom"},
						{Label: "All Effects Off", Value: "all_off"},
						{Label: "All Mic Effects Off", Value: "mic_off"},
						{Label: "All Camera Effects Off", Value: "camera_off"},
						{Label: "Restore Previous Live Effects", Value: "restore_previous_live"},
					},
				},
				{
					Key:         "effectsJson",
					Label:       "Effects JSON Array",
					Type:        "multiline",
					Section:     "General",
					Default:     `[{"effectId":"background_blur","enabled":true,"params":{"strength":0.5,"mode":"quality"}},{"effectId":"noise_removal","enabled":true,"params":{"strength":0.65}}]`,
					Placeholder: `[{"effectId":"noise_removal","enabled":true,"params":{"strength":0.65}}]`,
					Help:        "Used when Preset Mode is Custom JSON Batch. Array of {\"effectId\", \"enabled\", optional \"params\"}.",
				},
			},
		},
		{
			UUID:         ActionSwitchDevice,
			Name:         "Switch Device",
			Category:     categoryBroadcast,
			Tooltip:      "Switch the active NVIDIA Broadcast camera, microphone, or speaker",
			Icon:         IconSwitchDevice(),
			DefaultTitle: "Device",
			DefaultColor: colorNvidia,
			Controllers:  []string{"Keypad"},
			SettingsSchema: []SettingField{
				{
					Key:     "device",
					Label:   "Target Device",
					Type:    "select",
					Section: "General",
					Options: buildDeviceOptions(devices),
					Help:    "Populated automatically when NVIDIA Broadcast is running (click Test Connection & Refresh Devices in Settings if empty).",
				},
				{
					Key:     "customKind",
					Label:   "Custom Kind Override",
					Type:    "select",
					Section: "Advanced",
					Default: "",
					Options: []SelectOption{
						{Label: "Use Target Device Selection", Value: ""},
						{Label: "Microphone", Value: "microphone"},
						{Label: "Camera", Value: "camera"},
						{Label: "Speaker", Value: "speaker"},
					},
				},
				{
					Key:         "customDeviceId",
					Label:       "Custom Device ID Override",
					Type:        "text",
					Section:     "Advanced",
					Placeholder: "Optional explicit deviceId",
				},
				{
					Key:         "width",
					Label:       "Camera Width (Optional)",
					Type:        "number",
					Section:     "Advanced",
					Placeholder: "e.g. 1920",
				},
				{
					Key:         "height",
					Label:       "Camera Height (Optional)",
					Type:        "number",
					Section:     "Advanced",
					Placeholder: "e.g. 1080",
				},
				{
					Key:         "frameRate",
					Label:       "Camera FPS (Optional)",
					Type:        "number",
					Section:     "Advanced",
					Placeholder: "e.g. 60",
				},
			},
		},
		{
			UUID:         ActionCameraResolution,
			Name:         "Camera Resolution / FPS",
			Category:     categoryBroadcast,
			Tooltip:      "Change the active NVIDIA Broadcast camera resolution and frame rate",
			Icon:         IconCameraRes(),
			DefaultTitle: "Cam Res",
			DefaultColor: colorNvidia,
			Controllers:  []string{"Keypad"},
			SettingsSchema: []SettingField{
				{
					Key:     "preset",
					Label:   "Resolution & FPS",
					Type:    "select",
					Section: "General",
					Default: "1920x1080@60",
					Options: buildResolutionOptions(devices),
				},
				{
					Key:     "width",
					Label:   "Custom Width",
					Type:    "number",
					Section: "Advanced",
					Default: 1920,
				},
				{
					Key:     "height",
					Label:   "Custom Height",
					Type:    "number",
					Section: "Advanced",
					Default: 1080,
				},
				{
					Key:     "frameRate",
					Label:   "Custom Frame Rate (FPS)",
					Type:    "number",
					Section: "Advanced",
					Default: 60,
				},
			},
		},
	}
}

func micProfileOptions(includeKeep bool) []SelectOption {
	var opts []SelectOption
	if includeKeep {
		opts = append(opts, SelectOption{Label: "Keep Current", Value: ""})
	}
	return append(opts,
		SelectOption{Label: "Default", Value: "default"},
		SelectOption{Label: "Bright", Value: "bright"},
		SelectOption{Label: "Full", Value: "full"},
		SelectOption{Label: "Warm", Value: "warm"},
	)
}

func allEffectOptions() []SelectOption {
	return []SelectOption{
		{Label: "Mic: Noise Removal", Value: "noise_removal"},
		{Label: "Mic: Room Echo Removal", Value: "room_echo_removal"},
		{Label: "Mic: Studio Voice", Value: "studio_voice"},
		{Label: "Speaker: Noise Removal", Value: "speaker_noise_removal"},
		{Label: "Speaker: Echo Removal", Value: "speaker_echo_removal"},
		{Label: "Camera: Background Blur", Value: "background_blur"},
		{Label: "Camera: Background Replace", Value: "background_replace"},
		{Label: "Camera: Background Remove", Value: "background_remove"},
		{Label: "Camera: Auto Frame", Value: "auto_frame"},
		{Label: "Camera: Eye Contact", Value: "eye_contact"},
		{Label: "Camera: Virtual Key Light", Value: "virtual_key_light"},
		{Label: "Camera: Vignette", Value: "vignette"},
		{Label: "Camera: Video Noise Removal", Value: "video_noise_removal"},
		{Label: "Camera: Video Super Resolution", Value: "video_super_resolution"},
		{Label: "Camera: Video Frame Generation", Value: "video_frame_generation"},
	}
}

func continuousEffectOptions() []SelectOption {
	return []SelectOption{
		{Label: "Mic: Noise Removal (Strength)", Value: "noise_removal"},
		{Label: "Mic: Room Echo Removal (Strength)", Value: "room_echo_removal"},
		{Label: "Speaker: Noise Removal (Strength)", Value: "speaker_noise_removal"},
		{Label: "Speaker: Echo Removal (Strength)", Value: "speaker_echo_removal"},
		{Label: "Camera: Background Blur (Strength)", Value: "background_blur"},
		{Label: "Camera: Auto Frame (Zoom)", Value: "auto_frame"},
		{Label: "Camera: Virtual Key Light (Warmth)", Value: "virtual_key_light"},
		{Label: "Camera: Vignette (Strength)", Value: "vignette"},
	}
}

func buildDeviceOptions(devices *DeviceList) []SelectOption {
	if devices == nil || (len(devices.Microphones) == 0 && len(devices.Cameras) == 0 && len(devices.Speakers) == 0) {
		return []SelectOption{
			{Label: "No devices loaded — refresh in Settings → NVIDIA Broadcast", Value: ""},
		}
	}
	opts := make([]SelectOption, 0, len(devices.Microphones)+len(devices.Cameras)+len(devices.Speakers))
	for _, mic := range devices.Microphones {
		opts = append(opts, SelectOption{
			Label: "[Mic] " + mic.Name,
			Value: "microphone||" + mic.ID,
		})
	}
	for _, cam := range devices.Cameras {
		opts = append(opts, SelectOption{
			Label: "[Camera] " + cam.Name,
			Value: "camera||" + cam.ID,
		})
	}
	for _, spk := range devices.Speakers {
		opts = append(opts, SelectOption{
			Label: "[Speaker] " + spk.Name,
			Value: "speaker||" + spk.ID,
		})
	}
	return opts
}

func buildResolutionOptions(devices *DeviceList) []SelectOption {
	defaults := []CameraResolution{
		{Width: 1920, Height: 1080, FrameRate: 60},
		{Width: 1920, Height: 1080, FrameRate: 30},
		{Width: 1280, Height: 720, FrameRate: 60},
		{Width: 1280, Height: 720, FrameRate: 30},
		{Width: 640, Height: 480, FrameRate: 30},
	}

	seen := make(map[string]struct{})
	var opts []SelectOption
	addRes := func(r CameraResolution) {
		if r.Width <= 0 || r.Height <= 0 {
			return
		}
		key := fmt.Sprintf("%dx%d@%d", r.Width, r.Height, r.FrameRate)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		label := fmt.Sprintf("%dx%d", r.Width, r.Height)
		if strings.TrimSpace(r.Label) != "" {
			label = fmt.Sprintf("%s (%dx%d)", r.Label, r.Width, r.Height)
		}
		if r.FrameRate > 0 {
			label = fmt.Sprintf("%s @ %d FPS", label, r.FrameRate)
		}
		opts = append(opts, SelectOption{Label: label, Value: key})
	}

	if devices != nil {
		for _, cam := range devices.Cameras {
			if cam.Active {
				for _, r := range cam.AvailableResolutions {
					addRes(r)
				}
				break
			}
		}
	}
	for _, r := range defaults {
		addRes(r)
	}
	opts = append(opts, SelectOption{Label: "Custom (Advanced fields)", Value: "custom"})
	return opts
}
