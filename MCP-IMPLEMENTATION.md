# NanoDesk MCP implementation

Approved 2026-12-01. Baseline: `013aa4b98f56328044ff6cb913db7c0254bac3cd`, annotated backup `backup/pre-mcp-plan-20261201`. Branch: `codex/embedded-mcp`.

Canonical plan: https://chatgpt.com/space/page_a319aadfefbc8191b2cae304ebf98556
Tool contracts: https://chatgpt.com/space/page_692ca3efcfd08191b9a45c43ff20fc3a
Stages/acceptance: https://chatgpt.com/space/page_74b7b92fb394819188a65a68cc5cde7f

## Required behavior

APP-only MCP, disabled initially. A human connects/authenticates the remote first. Each remote tab has its own IPv4-loopback Streamable HTTP listener, OS-selected or manually specified port and random bearer token; it never accepts a target/session selector. Use the official Go MCP SDK, with its dependencies isolated from Web/Server.

AI must request control and a human must approve, both initially and after Esc. While controlling, show yellow gradient border and block human input to that remote view. Physical Esc only when NanoDesk is foreground stops the current tab, invalidates queued input, releases keys/buttons, and restores human operation. AI Escape goes directly to the remote. All tools except get_control_state/request_control are blocked after Esc, including screenshots, job outputs/progress/cancel; return HUMAN_STOPPED with 人員手動停止控制. Running Shell/transfers continue. Reapproval never resurrects old queued work.

View: remote info, monitors, screenshots. Standard: also keyboard/mouse/combos. Admin/full: also PowerShell and file/folder tools. Host rechecks current authorization and AI grant; manual file-transfer roles remain unchanged.

Screenshots select a monitor without switching the shared video stream. frame_ref binds source epoch and monitor geometry; input must use that monitor, never currentMonitor. Include actual dimensions, freshness and source/geometry version; discard late outputs after stop.

PowerShell is a persistent per-remote terminal under the ordinary APP user/elevation, never the SYSTEM capture broker. Keep cwd/variables/modules. Async job ID with bounded output and proper script-error/native-exit distinction. Network loss keeps running jobs; reconnect and fresh human approval required to read results. Revoking full control stops Shell. Host APP true exit stops Shell and pauses/checkpoints transfers; X only hides. No automatic Shell replay or AI permission restoration after restart.

Shared resumable transfer engine for manual + MCP. Upload/download accept absolute source and final destination paths; preserve nested/empty folders and Unicode. File conflict by default, explicit overwrite required; folder conflict before writes, explicit merge required, merge does not imply overwrite. Persistent transfer identity/verified ranges and source hashes; source/part/junction replacement must not splice wrong bytes. Pause/network loss retains checkpoint; cancel deletes incomplete parts/checkpoint, completed files remain. Keep video/control priority, bounded queues. MCP close presents job list and human keep/stop choice.

## Stages

- [x] 1. Correlated operations, remote completion, grant generations, stop/input priority, bounded dedup/UNKNOWN.
- [x] 2. Per-tab loopback MCP and independent monitor screenshot.
- [x] 3. Input tools, native UI grant/gradient/exclusivity/Esc/reapproval.
- [x] 4. Persistent host Shell manager and reconnect/revocation lifecycle.
- [x] 5. Shared durable transfers + manual pause/resume/cancel UI.
- [x] 6. File tools, job-list UI, automated role/isolation/fault tests and APP/Web verification builds.

Implementation and automated verification completed. Version 0.1.1 separates heartbeat capacity, permits 3-second responses within a 5-second AI lease, avoids waiting behind input injection, and distinguishes interrupted control from human Esc. Updated cross-machine testing passed human clicks without false stop, 1920x1080 capture, mouse/keyboard Recycle Bin deletion, remote PowerShell text creation and MCP download with matching size/SHA-256. AI control was released afterward. Multi-monitor, secure desktop, physical Esc, bulk folder/resume and chosen native AI-client acceptance remain manual. Current experimental binary: `NanoDesk-App-MCP-HeartbeatFix.exe`; production binaries and installed service remain unchanged. See `MCP.md` for usage and limits and `TESTING.md` for evidence.

Do not push or publish without instruction. Keep Web below 8,000,000 bytes; do not rebuild/deploy Server unnecessarily. Known preexisting capture TestGDIRepeatedInitReleasesHandles fails with Access is denied in sandbox. All new tests and limitations must be reported accurately.
