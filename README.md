<p align="center">
  <img src="assets/logo.svg" alt="PoundControl-NvidiaBroadcast Logo" width="128" height="128" />
</p>

# PoundControl-NvidiaBroadcast

A sandboxed WebAssembly (`.wasm`) NVIDIA Broadcast plugin for [PoundControl](https://github.com/mrpoundsign/PoundControl), communicating directly with NVIDIA Broadcast **2.3.0+** over its local loopback MCP HTTP gateway (`http://127.0.0.1:18100/gateway`, auto-probing `18100–18109`).

## Requirements

- **NVIDIA Broadcast 2.3.0+** running on Windows (provides the local loopback gateway on `127.0.0.1:18100–18109`).
- **PoundControl** with WebAssembly plugin support.

## Actions Included (7)

- **Mic Voice Mode** — One-tap toggle or direct switch between **Studio Voice** (`default`, `bright`, `full`, `warm`) and **Noise + Room Echo Removal** (or **All Mic Effects Off**), resolving Broadcast's `studio_voice` ↔ `noise_removal` conflict in a single batched request.
- **Toggle Effect** — Toggle, Force On, or Force Off any of the 15 live NVIDIA Broadcast camera, microphone, and speaker effects with optional parameter overrides and automatic conflict resolution.
- **Effect Strength Dial** *(Encoder + Keypad)* — Rotate to adjust continuous intensity/zoom/warmth (`0–100%`) with live gauge feedback across Desktop, LAN Web Deck, and Wear OS; press to toggle the effect on/off.
- **Camera Background Mode** — Toggle Blur, switch directly to Blur / Remove / Replace / Off, or cycle through background modes cleanly.
- **Apply Effect Preset** — Execute a custom JSON batch of `set_effects` changes, turn off all / mic / camera effects, or restore previous live effects.
- **Switch Device** — Switch the active NVIDIA Broadcast camera, microphone, or speaker using live hardware dropdowns populated from `list_devices`.
- **Camera Resolution / FPS** — Switch the active camera's resolution and frame rate (e.g. `1080p 60`, `1080p 30`, `720p 60`).

## Building

Requires **Go 1.27+**.

### Windows (PowerShell)
```powershell
.\build.ps1
```

### Linux / macOS / WSL
```bash
./build.sh
```

Output is written to `build/bin/poundcontrol-nvidiabroadcast.wasm`.

## Setup in PoundControl

1. Copy `build/bin/poundcontrol-nvidiabroadcast.wasm` into PoundControl's WebAssembly plugins folder (or add `build/bin/` as an **Extra Wasm Plugin Path** in PoundControl **Settings → Plugins**).
2. Ensure **NVIDIA Broadcast 2.3.0+** is running.
3. Open **Settings → NVIDIA Broadcast** and click **Test Connection & Refresh Devices** to verify the gateway port (`18100–18109`) and populate live camera/mic/speaker dropdowns.
4. Drag actions onto your deck grid or encoder dials.
