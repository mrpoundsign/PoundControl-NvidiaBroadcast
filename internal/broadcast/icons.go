package broadcast

import (
	"encoding/base64"
	"strings"
)

func svgDataURI(svg string) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(svg)))
}

// IconPluginLogo returns the PoundControl-NvidiaBroadcast plugin emblem as a data URI.
func IconPluginLogo() string {
	return svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 144 144" width="144" height="144">
  <rect x="6" y="6" width="132" height="132" rx="26" ry="26" fill="#0A0A0C" stroke="#76B900" stroke-width="6"/>
  <rect x="52" y="28" width="28" height="46" rx="14" ry="14" fill="none" stroke="#FFFFFF" stroke-width="7"/>
  <path d="M39 60 V66 C39 81 51 93 66 93 C81 93 93 81 93 66 V60" fill="none" stroke="#76B900" stroke-width="7" stroke-linecap="round"/>
  <line x1="66" y1="93" x2="66" y2="112" stroke="#76B900" stroke-width="7" stroke-linecap="round"/>
  <line x1="49" y1="112" x2="83" y2="112" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <path d="M101 44 C109 53 109 71 101 80" fill="none" stroke="#76B900" stroke-width="6" stroke-linecap="round"/>
  <path d="M113 34 C126 49 126 75 113 90" fill="none" stroke="#76B900" stroke-width="6" stroke-linecap="round"/>
  <circle cx="110" cy="110" r="6" fill="#38BDF8"/>
  <circle cx="94" cy="110" r="6" fill="#38BDF8"/>
  <circle cx="110" cy="94" r="6" fill="#38BDF8"/>
</svg>`)
}

// IconMicVoiceMode returns the Mic Voice Mode icon (microphone + dual signal arcs).
func IconMicVoiceMode() string {
	return svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 144 144" width="144" height="144">
  <rect x="50" y="22" width="28" height="48" rx="14" ry="14" fill="none" stroke="#FFFFFF" stroke-width="7"/>
  <path d="M36 56 V62 C36 78 48 90 64 90 C80 90 92 78 92 62 V56" fill="none" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <line x1="64" y1="90" x2="64" y2="108" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <line x1="46" y1="108" x2="82" y2="108" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <path d="M101 38 C110 49 110 69 101 80" fill="none" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <path d="M114 27 C127 44 127 74 114 91" fill="none" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
</svg>`)
}

// IconToggleEffect returns the Toggle Effect AI sliders icon.
func IconToggleEffect() string {
	return svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 144 144" width="144" height="144">
  <line x1="28" y1="40" x2="116" y2="40" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <circle cx="54" cy="40" r="10" fill="#FFFFFF"/>
  <line x1="28" y1="72" x2="116" y2="72" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <circle cx="92" cy="72" r="10" fill="#FFFFFF"/>
  <line x1="28" y1="104" x2="116" y2="104" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <circle cx="66" cy="104" r="10" fill="#FFFFFF"/>
</svg>`)
}

// IconEffectDial returns the Effect Strength Dial rotary gauge icon.
func IconEffectDial() string {
	return svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 144 144" width="144" height="144">
  <path d="M36 96 A44 44 0 1 1 108 96" fill="none" stroke="#FFFFFF" stroke-width="8" stroke-linecap="round"/>
  <circle cx="72" cy="72" r="14" fill="none" stroke="#FFFFFF" stroke-width="7"/>
  <line x1="72" y1="72" x2="96" y2="48" stroke="#FFFFFF" stroke-width="8" stroke-linecap="round"/>
  <circle cx="72" cy="108" r="5" fill="#FFFFFF"/>
</svg>`)
}

// IconBackgroundMode returns the Camera Background Mode person + backdrop frame icon.
func IconBackgroundMode() string {
	return svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 144 144" width="144" height="144">
  <rect x="24" y="24" width="96" height="84" rx="14" ry="14" fill="none" stroke="#FFFFFF" stroke-width="7"/>
  <circle cx="72" cy="54" r="14" fill="none" stroke="#FFFFFF" stroke-width="7"/>
  <path d="M44 98 C46 80 58 74 72 74 C86 74 98 80 100 98" fill="none" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round"/>
  <line x1="34" y1="38" x2="46" y2="38" stroke="#FFFFFF" stroke-width="6" stroke-linecap="round"/>
  <line x1="98" y1="38" x2="110" y2="38" stroke="#FFFFFF" stroke-width="6" stroke-linecap="round"/>
</svg>`)
}

// IconEffectPreset returns the Apply Effect Preset stacked layers icon.
func IconEffectPreset() string {
	return svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 144 144" width="144" height="144">
  <polygon points="72,22 118,46 72,70 26,46" fill="none" stroke="#FFFFFF" stroke-width="7" stroke-linejoin="round"/>
  <polyline points="26,72 72,96 118,72" fill="none" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round" stroke-linejoin="round"/>
  <polyline points="26,96 72,120 118,96" fill="none" stroke="#FFFFFF" stroke-width="7" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)
}

// IconSwitchDevice returns the Switch Device bidirectional swap icon.
func IconSwitchDevice() string {
	return svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 144 144" width="144" height="144">
  <line x1="30" y1="52" x2="110" y2="52" stroke="#FFFFFF" stroke-width="8" stroke-linecap="round"/>
  <polyline points="92,34 112,52 92,70" fill="none" stroke="#FFFFFF" stroke-width="8" stroke-linecap="round" stroke-linejoin="round"/>
  <line x1="114" y1="92" x2="34" y2="92" stroke="#FFFFFF" stroke-width="8" stroke-linecap="round"/>
  <polyline points="52,74 32,92 52,110" fill="none" stroke="#FFFFFF" stroke-width="8" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)
}

// IconCameraRes returns the Camera Resolution / FPS camera lens frame icon.
func IconCameraRes() string {
	return svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 144 144" width="144" height="144">
  <rect x="20" y="38" width="76" height="62" rx="12" ry="12" fill="none" stroke="#FFFFFF" stroke-width="7"/>
  <circle cx="58" cy="69" r="16" fill="none" stroke="#FFFFFF" stroke-width="7"/>
  <polygon points="96,56 124,42 124,96 96,82" fill="none" stroke="#FFFFFF" stroke-width="7" stroke-linejoin="round"/>
</svg>`)
}
