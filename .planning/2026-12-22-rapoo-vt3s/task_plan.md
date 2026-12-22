# Rapoo VT3s

## Goal
Integrate Rapoo VT3s with Mouse Hub, including 2-minute daily and 10-minute gaming sleep presets. Preserve the current disabled sleep setting after validation.

### Phase 1: Evidence
**Status:** complete
- [x] Locate Windows discovery entry and build commands.
- [x] Trace VT3s sleep settings and establish the connected hardware baseline.

### Phase 2: Integrate and verify
**Status:** complete
- [x] Implement receiver, presets, conflict detection, UI, and diagnostics.
- [x] Verify real device writes and restore the disabled baseline.

### Phase 3: Complete core tuning and cut over
**Status:** complete
- [x] Capture report rate, performance mode, Motion Sync and LOD from A HUB.
- [x] Integrate the captured fields, preserving existing board settings unless explicitly configured.
- [x] Run focused tests and hardware restoration; switch the running Mouse Hub build.

### Phase 4: Radio policy and communication protocol
**Status:** complete
- [x] Capture each official option and restore the initial configuration.
- [x] Add profile controls and verified read/write, defaulting to keeping device values.
- [x] Verify on the receiver and ship the new running build.
- [x] Try 1000 Hz + Office directly, confirm the firmware-selected mode, and restore the baseline.

### Phase 5: Battery, device image, and explicit profile settings
**Status:** complete
- [x] Correlate battery with the official protocol and independent HID telemetry; validate without changing sleep.
- [x] Add the VT3s device image using the existing image pipeline.
- [x] Use only real options in the Rapoo UI. Initialize missing legacy values from hardware before any profile writes so each profile reapplies its own settings.
- [x] Verify on the receiver and in the native UI before switching the running build.

### Phase 6: Charging status
**Status:** complete
- [x] Determine the VT3s charging indicator from vendor code and device reports.
- [x] Add charging state without altering sleep or profiles.
- [x] Verify and switch the running build.

### Phase 7: AHUB 2.0 and VT2 RT V2
**Status:** complete
- [x] Recognize both official processes; do not compete for HID requests.
- [x] Use passive report 7 for battery changes and retain explicit reads.
- [x] Support the connected VT2 RT V2 receiver using Mouse Hub profiles, without slot management.
- [x] Verify on the receiver, native UI and isolated profiles, then install with rollback.

### Phase 8: VT2 RT 按键触发
**Status:** complete
- [x] Recover the A HUB 2.0 mouse RT protocol, ranges and live VT2 RT values.
- [x] Implement active-bank reads/writes, per-profile RT settings, native page and HTTP-free QA coverage.
- [x] Focused backend/native tests, Windows GUI candidate, and isolated QA screenshots of all four tabs.
- [x] Verify live RT writes and exact restoration (`phase8-live-verify.log`; restored baseline byte-for-byte, including sleep 120 s).
- [x] Install candidate with rollback, preserve data/visibility, and verify installed readback (PID 21280, hidden; config SHA-256 `18913db6…`).

## Errors Encountered
- Semantic find unavailable (403); use known source hits and targeted grep.
- Official A HUB restarts with a painted header and blank content, although activating known navigation targets produces successful HID replies. Restarting Col05 via PnP requested an OS reboot; no reboot performed and Col05 remains `OK`, `CM_PROB_NONE`. Verify controls through normal rendering or retained page geometry and corroborated HID messages.
