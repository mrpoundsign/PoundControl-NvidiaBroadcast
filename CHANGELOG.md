# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

## v0.1.0 — 2026-12-06

### Added
- Initial standalone WebAssembly (`.wasm`) NVIDIA Broadcast plugin for PoundControl targeting NVIDIA Broadcast 2.3.0+'s local loopback MCP HTTP gateway (`http://127.0.0.1:18100/gateway`, auto-probing `18100–18109`).
- **Mic Voice Mode** action for one-tap switching between **Studio Voice** (with `default`, `bright`, `full`, and `warm` profiles) and **Noise + Room Echo Removal** (with optional strength overrides and conflict resolution in a single batched `set_effects` call).
- **Toggle Effect** action supporting all 15 live camera, microphone, and speaker effects with automatic conflict resolution and per-effect parameter overrides.
- **Effect Strength Dial** action (Encoder + Keypad press-to-toggle) with live percentage and gauge feedback for all 8 continuous effects.
- **Camera Background Mode** action for toggling, selecting, or cycling Off / Blur / Remove / Replace backgrounds.
- **Apply Effect Preset** action supporting custom JSON batches, All Off, Mic Off, Camera Off, and Restore Previous Live Effects.
- **Switch Device** and **Camera Resolution / FPS** actions with live hardware dropdown population via `pc_register_actions` on startup and manual refresh.
- Shared background state polling timer with automatic offline recovery.
