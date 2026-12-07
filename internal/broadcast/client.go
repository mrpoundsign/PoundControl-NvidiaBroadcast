package broadcast

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// DefaultPort is the default NVIDIA Broadcast 2.3+ local MCP gateway port.
	DefaultPort = 18100
	// MinPort is the start of NVIDIA Broadcast's loopback port range.
	MinPort = 18100
	// MaxPort is the end of NVIDIA Broadcast's loopback port range.
	MaxPort = 18109
	// GatewayPath is the Streamable HTTP endpoint path served by NVIDIA Broadcast.
	GatewayPath = "/gateway"

	discoverPrimaryTimeoutMs = 1200
	discoverProbeTimeoutMs   = 300
	discoverTotalBudget      = 2200 * time.Millisecond
	defaultToolTimeoutMs     = 4000
)

// NormalizePort clamps invalid port numbers to DefaultPort.
func NormalizePort(port int) int {
	if port < MinPort || port > MaxPort {
		return DefaultPort
	}
	return port
}

// GatewayURL returns the local loopback MCP HTTP gateway URL for a port.
func GatewayURL(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", NormalizePort(port), GatewayPath)
}

// BroadcastState represents the live effect state returned by get_broadcast_state and set_effects.
type BroadcastState struct {
	Camera     map[string]EffectState `json:"camera,omitempty"`
	Microphone map[string]EffectState `json:"microphone,omitempty"`
	Speaker    map[string]EffectState `json:"speaker,omitempty"`
	Warnings   []StateWarning         `json:"warnings,omitempty"`
}

// StateWarning describes an enabled effect that cannot run without a selected device.
type StateWarning struct {
	Code            string   `json:"code"`
	DeviceType      string   `json:"deviceType"`
	AffectedEffects []string `json:"affectedEffects"`
	Message         string   `json:"message"`
}

// EffectState holds the enabled state and parameters for a single NVIDIA Broadcast effect.
type EffectState struct {
	Enabled      bool     `json:"enabled"`
	Strength     *float64 `json:"strength,omitempty"`
	Zoom         *float64 `json:"zoom,omitempty"`
	Warmth       *float64 `json:"warmth,omitempty"`
	Mode         string   `json:"mode,omitempty"`
	MicProfile   string   `json:"micProfile,omitempty"`
	ImagePath    string   `json:"imagePath,omitempty"`
	FaceTracking *bool    `json:"faceTracking,omitempty"`
	OutputWidth  *int     `json:"outputWidth,omitempty"`
	OutputHeight *int     `json:"outputHeight,omitempty"`
	Multiplier   *int     `json:"multiplier,omitempty"`
	Model        string   `json:"model,omitempty"`
}

// EffectChange describes a single effect update for set_effects.
// Params must be nil when Enabled is false per the NVIDIA Broadcast schema.
type EffectChange struct {
	EffectID string         `json:"effectId"`
	Enabled  bool           `json:"enabled"`
	Params   map[string]any `json:"params,omitempty"`
}

// SetEffectsResult represents the structured response from set_effects.
type SetEffectsResult struct {
	Success bool             `json:"success"`
	Event   string           `json:"event,omitempty"`
	State   BroadcastState   `json:"state"`
	Failed  []EffectFailure  `json:"failed,omitempty"`
	Skipped []EffectConflict `json:"skipped,omitempty"`
}

// EffectFailure reports an effect that could not be applied.
type EffectFailure struct {
	EffectID   string `json:"effectId"`
	Reason     string `json:"reason"`
	DeviceType string `json:"deviceType,omitempty"`
	ImagePath  string `json:"imagePath,omitempty"`
}

// EffectConflict reports an effect skipped due to an active conflicting effect.
type EffectConflict struct {
	EffectID      string   `json:"effectId"`
	ConflictsWith []string `json:"conflictsWith"`
}

// DeviceList holds available cameras, microphones, and speakers from list_devices.
type DeviceList struct {
	Cameras     []CameraDevice `json:"cameras,omitempty"`
	Microphones []AudioDevice  `json:"microphones,omitempty"`
	Speakers    []AudioDevice  `json:"speakers,omitempty"`
	Note        string         `json:"note,omitempty"`
}

// CameraDevice describes a camera returned by list_devices.
type CameraDevice struct {
	ID                   string             `json:"id"`
	Name                 string             `json:"name"`
	Active               bool               `json:"active"`
	CurrentResolution    *CameraResolution  `json:"currentResolution,omitempty"`
	AvailableResolutions []CameraResolution `json:"availableResolutions,omitempty"`
}

// AudioDevice describes a microphone or speaker returned by list_devices.
type AudioDevice struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// CameraResolution represents a camera width, height, frameRate, and display label.
type CameraResolution struct {
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	FrameRate int    `json:"frameRate"`
	Label     string `json:"label,omitempty"`
}

// DeviceSwitchResult represents the structured response from set_active_device.
type DeviceSwitchResult struct {
	Success    bool              `json:"success"`
	Message    string            `json:"message,omitempty"`
	Changed    bool              `json:"changed,omitempty"`
	Resolution *CameraResolution `json:"resolution,omitempty"`
}

// ResolutionResult represents the structured response from set_camera_resolution.
type ResolutionResult struct {
	Success    bool              `json:"success"`
	Message    string            `json:"message,omitempty"`
	Changed    bool              `json:"changed,omitempty"`
	AlreadySet bool              `json:"alreadySet,omitempty"`
	Resolution *CameraResolution `json:"resolution,omitempty"`
}

// Client invokes NVIDIA Broadcast MCP tools over PoundControl's sandboxed HTTP host import.
type Client struct {
	host Host
	seq  atomic.Uint64
}

// NewClient constructs a new NVIDIA Broadcast MCP gateway client.
func NewClient(host Host) *Client {
	return &Client{host: host}
}

type rpcRequest struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      uint64    `json:"id"`
	Method  string    `json:"method"`
	Params  rpcParams `json:"params"`
}

type rpcParams struct {
	Name      string `json:"name"`
	Arguments any    `json:"arguments"`
}

type rpcResponse struct {
	JSONRPC string     `json:"jsonrpc"`
	ID      any        `json:"id"`
	Error   *rpcError  `json:"error,omitempty"`
	Result  *rpcResult `json:"result,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResult struct {
	IsError           bool              `json:"isError,omitempty"`
	StructuredContent json.RawMessage   `json:"structuredContent,omitempty"`
	Content           []rpcContentBlock `json:"content,omitempty"`
}

type rpcContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// DiscoverPort probes preferredPort first, then falls back across 18100..18109 within a bounded budget.
func (c *Client) DiscoverPort(preferredPort int) (int, BroadcastState, error) {
	preferred := NormalizePort(preferredPort)
	start := c.host.Now()

	state, err := c.getBroadcastStateWithTimeout(preferred, "all", discoverPrimaryTimeoutMs)
	if err == nil {
		return preferred, state, nil
	}

	lastErr := err
	for port := MinPort; port <= MaxPort; port++ {
		if port == preferred {
			continue
		}
		if c.host.Now().Sub(start) >= discoverTotalBudget {
			break
		}
		state, err = c.getBroadcastStateWithTimeout(port, "all", discoverProbeTimeoutMs)
		if err == nil {
			return port, state, nil
		}
		lastErr = err
	}
	return 0, BroadcastState{}, fmt.Errorf("NVIDIA Broadcast gateway unreachable on ports %d-%d: %w", MinPort, MaxPort, lastErr)
}

// GetBroadcastState reads the live effect state for camera, microphone, speaker, or all.
func (c *Client) GetBroadcastState(port int, effectType string) (BroadcastState, error) {
	return c.getBroadcastStateWithTimeout(port, effectType, defaultToolTimeoutMs)
}

func (c *Client) getBroadcastStateWithTimeout(port int, effectType string, timeoutMs int) (BroadcastState, error) {
	if strings.TrimSpace(effectType) == "" {
		effectType = "all"
	}
	var out BroadcastState
	err := c.callTool(port, timeoutMs, "get_broadcast_state", map[string]any{
		"effectType": effectType,
	}, &out)
	return out, err
}

// SetEffects applies a batched list of effect changes in a single set_effects call.
func (c *Client) SetEffects(port int, changes []EffectChange) (SetEffectsResult, error) {
	cleaned := make([]EffectChange, len(changes))
	for i, ch := range changes {
		cleaned[i] = EffectChange{
			EffectID: ch.EffectID,
			Enabled:  ch.Enabled,
		}
		if ch.Enabled && len(ch.Params) > 0 {
			cleaned[i].Params = ch.Params
		}
	}
	var out SetEffectsResult
	err := c.callTool(port, defaultToolTimeoutMs, "set_effects", map[string]any{
		"effects": cleaned,
	}, &out)
	return out, err
}

// RestorePreviousLive restores live effects suspended by file processing.
func (c *Client) RestorePreviousLive(port int) (SetEffectsResult, error) {
	var out SetEffectsResult
	err := c.callTool(port, defaultToolTimeoutMs, "set_effects", map[string]any{
		"action": "restore_previous_live",
	}, &out)
	return out, err
}

// ListDevices fetches cameras, microphones, and speakers from NVIDIA Broadcast.
func (c *Client) ListDevices(port int, kind string) (DeviceList, error) {
	if strings.TrimSpace(kind) == "" {
		kind = "all"
	}
	var out DeviceList
	err := c.callTool(port, defaultToolTimeoutMs, "list_devices", map[string]any{
		"kind": kind,
	}, &out)
	return out, err
}

// SetActiveDevice switches the active camera, microphone, or speaker.
func (c *Client) SetActiveDevice(port int, kind, deviceID string, width, height, frameRate int) (DeviceSwitchResult, error) {
	args := map[string]any{
		"kind":     kind,
		"deviceId": deviceID,
	}
	if kind == "camera" && width > 0 && height > 0 {
		args["width"] = width
		args["height"] = height
		if frameRate > 0 {
			args["frameRate"] = frameRate
		}
	}
	var out DeviceSwitchResult
	err := c.callTool(port, defaultToolTimeoutMs, "set_active_device", args, &out)
	return out, err
}

// SetCameraResolution changes the resolution and optional FPS of the active camera.
func (c *Client) SetCameraResolution(port int, deviceID string, width, height, frameRate int) (ResolutionResult, error) {
	args := map[string]any{
		"deviceId": deviceID,
		"width":    width,
		"height":   height,
	}
	if frameRate > 0 {
		args["frameRate"] = frameRate
	}
	var out ResolutionResult
	err := c.callTool(port, defaultToolTimeoutMs, "set_camera_resolution", args, &out)
	return out, err
}

func (c *Client) callTool(port, timeoutMs int, name string, args any, out any) error {
	if args == nil {
		args = map[string]any{}
	}
	reqPayload, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      c.seq.Add(1),
		Method:  "tools/call",
		Params: rpcParams{
			Name:      name,
			Arguments: args,
		},
	})
	if err != nil {
		return fmt.Errorf("encode MCP request %s: %w", name, err)
	}

	resp := c.host.HTTPRequest(HTTPRequest{
		Method: "POST",
		URL:    GatewayURL(port),
		Headers: map[string]string{
			"Content-Type": "application/json",
			"Accept":       "application/json, text/event-stream",
		},
		Body:      string(reqPayload),
		TimeoutMs: timeoutMs,
	})
	if resp.Error != "" {
		return fmt.Errorf("%s transport error: %s", name, resp.Error)
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return fmt.Errorf("%s HTTP %d: %s", name, resp.Status, truncateBody(resp.Body))
	}

	rawJSON := extractJSONPayload(resp.Body)
	if rawJSON == "" {
		return fmt.Errorf("%s returned empty body", name)
	}

	var rpcResp rpcResponse
	if err := json.Unmarshal([]byte(rawJSON), &rpcResp); err != nil {
		return fmt.Errorf("decode MCP response %s: %w", name, err)
	}
	if rpcResp.Error != nil {
		return fmt.Errorf("%s RPC error %d: %s", name, rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if rpcResp.Result == nil {
		return fmt.Errorf("%s returned empty result", name)
	}

	payload := strings.TrimSpace(string(rpcResp.Result.StructuredContent))
	if payload == "" || payload == "null" {
		for _, block := range rpcResp.Result.Content {
			if strings.TrimSpace(block.Text) != "" {
				payload = strings.TrimSpace(block.Text)
				break
			}
		}
	}
	if rpcResp.Result.IsError {
		if payload != "" {
			return fmt.Errorf("%s tool error: %s", name, truncateBody(payload))
		}
		return fmt.Errorf("%s tool error", name)
	}
	if out == nil {
		return nil
	}
	if payload == "" || payload == "null" {
		return fmt.Errorf("%s returned no structured content", name)
	}
	if err := json.Unmarshal([]byte(payload), out); err != nil {
		return fmt.Errorf("decode %s structured content: %w", name, err)
	}
	return nil
}

func extractJSONPayload(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return trimmed
	}
	// Fallback for SSE-framed responses ("event: message\ndata: {...}").
	var lastData string
	for line := range strings.SplitSeq(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, "data:"); ok {
			candidate := strings.TrimSpace(after)
			if candidate != "" && candidate != "[DONE]" {
				lastData = candidate
			}
		}
	}
	if lastData != "" {
		return lastData
	}
	return trimmed
}

func truncateBody(s string) string {
	s = strings.TrimSpace(s)
	const maxLen = 160
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
