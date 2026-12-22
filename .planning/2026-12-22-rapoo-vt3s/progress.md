# Progress Log

## Session: 2026-12-22

- Wired receiver discovery, sleep configuration and foreground profile switching into Mouse Hub. A HUB blocks Rapoo communication while running.
- Targeted Go tests and Windows GUI build passed. Native QA window displayed the VT3s sleep page and 2-minute daily default.
- `hardware-verification.json`: real receiver passed 120 s, 600 s and disabled writes with readback. Separate `cmd/readback` confirmed `sleepSeconds: 0` after restoration.
- Restarted A HUB; the production probe identified the receiver but refused Rapoo I/O as intended.

## Core tuning and cutover

- Targeted Go tests and Windows GUI build passed. Observed the native performance and advanced pages in the isolated QA window.
- `hardware-core.json`: verified writes and readback for all seven rates, six mode codes, Motion Sync on/off, LOD 1.0/1.5/2.0 mm, and sleep off/2/10/120 minutes. Restored the original per-rate mode bank and confirmed the active 4000 Hz/frenzy, Motion Sync off, 1.0 mm LOD and sleep off.
- Windows start and foreground-switch smoke used isolated data and a real PowerShell window; hardware readback confirmed 120 → 600 → 120 seconds while all other VT3s settings remained unchanged. A HUB exited. The release executable replaced the running `build/MouseHub.exe`; the original executable was saved as `build/MouseHub.pre-vt3s.exe`, and the existing user config was byte-for-byte unchanged. Final production readback shows daily sleep at 120 seconds.

## Wireless settings

- Targeted Go tests and Windows release build passed. Native QA displayed both new cards, and clicking and saving the adaptive RF and initial protocol choices persisted them in isolated config.
- Disabled VT3s sleep after the mouse woke. `hardware-radio.log` confirms all four RF/protocol pairs and no-override, with other settings unchanged and the baseline restored. `office-1000.log` confirms that the firmware acknowledges mode 0 at 1000 Hz but reads back mode 2 (Fire), not Office; the previous Balanced mode was restored.
- Switched to the new `build/MouseHub.exe` only after hardware and UI acceptance; the prior executable remains `build/MouseHub.pre-radio.exe`. Production config is byte-for-byte unchanged, A HUB is stopped, final readback is 1000 Hz/Balanced, full RF, Turbo, LOD 1.0 mm, Motion Sync off, and 2 minutes of sleep in the daily profile.

## Battery, image, and explicit profile settings

- Targeted Go tests and Windows release build passed. Native QA displayed the VT3s picture and battery card and saved explicit RF/protocol choices while retaining initialized rate and mode.
- Live diagnostic readback returned 100% before and after deployment, with sleep still 120 seconds. No sleep changes or official app restart during this stage. Charging state is not asserted.
- Started the new `build/MouseHub.exe` after verification; the previous executable is `build/MouseHub.pre-vt3s-battery.exe`. Production configuration is byte-for-byte unchanged: daily adaptive RF/Turbo/2 minutes, game full RF/initial protocol/10 minutes.

## Charging status

- Verified with A HUB offline and Mouse Hub stopped: charger attached → unplugged read 100% true → 100% false in `cmd/readback` and `--probe`. Both returned unchanged settings (120 s). Fast charge covered by official resource evidence and decoder test only.
- Rapoo/readback tests and focused hub/native tests passed. Windows GUI build passed. Isolated native QA showed the charging icon and text on both cards (`charge-qa.png`). Formatting matched gofmt modulo Windows CRLF.
- Installed `build/MouseHub.exe` after backing up `build/MouseHub.pre-vt3s-charging.exe`. Installed probe showed 100%, false. Restarted hidden (PID 13856). Config remained byte-identical (SHA256 c559ea86012897f347fa8096a95fd84cece0be13a12a523890ed74074c1a7dd9).

## AHUB 2.0, passive battery, and VT2 RT

- Conflict detection now recognizes both `A HUB.exe` and `RAPOO AHUB 2.0.exe` (exact executable names, including helper names excluded by tests) and reports both in the UI and error messages.
- Both Rapoo receivers pair their control collection with the vendor telemetry collection: VT3s `24AE:1411` Col09 and VT2 RT `24AE:1B20` Col08. `WatchBattery` uses read-only overlapped input reports (report ID 7, status byte 7, percent byte 8); live capture received four charging reports (98%) from VT2 RT without HID output requests. Hub engine tests cover receiver scoping, duplicate suppression, unknown state, conflict stop/resume, removal/reconnect, and clone-state charging pointer isolation.
- VT2 RT V2 support uses model-specific PID/model/LOD limits and the active bank from global `0x010c` (8 banks at `0x600+n*0x400`), preserving other banks. Live read/write verification (`phase7-verify.log`) covered 8000 Hz/Frenzy/LOD 17/Motion Sync on/adaptive RF/initial protocol and 125 Hz/Office/LOD 7/off/full RF/Turbo, then restored the baseline exactly. A write-ACK payload byte is not an error status; the implementation now relies on protocol status and exact readback.
- Focused Rapoo/platform/hub/readback/verify tests and root Rapoo/QA/device-page tests passed. Windows GUI candidate built. Isolated native QA screenshots `phase7-vt2rt-home.png`, `phase7-vt2rt-parameters.png`, `phase7-vt2rt-performance.png`, and `phase7-vt3s-parameters.png` show both Rapoo devices charging at 82%, VT2 RT LOD 0.7–1.7 mm, VT3s LOD 1.0–2.0 mm, and separate drafts.
- Installed `build/MouseHub.exe` (SHA-256 `cee43fdfaf61f1fe0bb661b9e09cfb6dcd0aebb46e6618f7d5996220d21437ea`), retaining rollback `build/MouseHub.pre-phase7.exe` (SHA-256 `3d97fbfbd0932d6b2868534278bd64319ccc64ea9c24faf51250072f82995dd7`). Installed probe shows VT2 RT 98%, charging, no conflicts, baseline settings; first normal hidden launch registered the new device-scoped profiles and applied its daily profile (sleep 120 s daily/600 s game; other VT2 RT settings unchanged). The pre-launch config is saved as `config-pre-phase7.json`; existing brand/VT3s settings are unchanged, while config SHA-256 changed from `c559ea86…` to `0f35211b750a14144152dc7520a3ede563025809649902559b32a9b620952dc7` solely by adding the two `rapoo:rapoo-43b15cf0c08b3b7e` entries. App is running hidden (PID 20364, window not visible).

## VT2 RT key-trigger settings

- Recovered the A HUB 2.0 mouse RT protocol from the installed JS SDK and corroborated it with read-only live probe readings: active-bank offsets `+740..+770`, 16 bytes for left/right trigger travel, RT switches and levels, feedback type and press/release levels, sound levels and volumes. Live values matched the user screenshot: left/right travel 1/3, RT on with level 2/2, feedback type 0, click feedback 4/4 and 3/3, sound 6/6, volume 0/0.
- Implemented `RTSettings` in `internal/rapoo` with validation, model support (VT2 RT only), block read/write/restore, per-profile persistence and initialization, QA defaults, and a native 按键触发 page with four tabs. Volume inputs accept 0–100; all changes are draft-only until save and are applied and read back per profile.
- Focused tests passed (`internal/rapoo`, `internal/platform`, `internal/hub`, `cmd/readback`, `cmd/verify`, root Rapoo/QA/device-page/offscreen tests); docs updated. Built `.planning/2026-12-22-rapoo-vt3s/MouseHub.phase8-rt.exe` and captured all four tabs in isolated QA: `phase8-rt-travel.png`, `phase8-rt-rapid.png`, `phase8-rt-vibration.png`, `phase8-rt-sound.png`.
- Two read-only attempts while Mouse Hub/A HUB were closed returned `雷柏 VT2 RT 返回异常状态 0x00` because VT2 RT is asleep. Config remained untouched at SHA-256 `0f35211b750a14144152dc7520a3ede563025809649902559b32a9b620952dc7`.
- After user wake, baseline readback matched the screenshot: 97–98% charging, travel 1/3, RT on with level 2/2, feedback type 0, click feedback 4/4 and 3/3, sound 6/6, volumes 0/0, poll 4000/frenzy/LOD 1.0 mm/sync off/RF full/Turbo/sleep 120 s. Live verification (`phase8-live-verify.log`) changed every RT byte group (travel, RT switches/levels, feedback type and press/release, sound levels/volumes, including left volume 100 and right volume 50), read back the exact new values, then restored the complete prior Settings byte-for-byte with sleep still 120 s; temporary probe deleted.
- Installed `build/MouseHub.exe` (candidate SHA-256 `e932ff6b829db388690b7eea4e09a68cab39cfc7b1aa41052e2c99c50cd3c7be`) after retaining rollback `build/MouseHub.pre-phase8.exe` (previous SHA-256 `cee43fdfaf61f1fe0bb661b9e09cfb6dcd0aebb46e6618f7d5996220d21437ea`) and config backup `config-pre-phase8.json` (SHA-256 `0f35211b750a14144152dc7520a3ede563025809649902559b32a9b620952dc7`). Candidate and installed `--probe` showed no conflicts and battery 98% charging. First hidden launch added `rapooRT` only to the two VT2 RT profile entries; deleting `rapooRT` from the new config matches the backup exactly, so existing brand/VT3s settings and daily/game sleep (120/600 s) are preserved. Config SHA-256 `18913db621c7e9718505315fad2516012382c78952a56404dfa8897e38852b85`. Stopped, verified installed readback returned the baseline settings and RT values, then relaunched hidden: PID 21280, window handle 0, config hash stable.
