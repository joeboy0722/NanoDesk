# Native desktop support service

This component is an opt-in Windows service for the native APP. It is intended
to keep an already logged-on console session controllable when Windows locks or
displays a secure desktop. It does not authenticate Windows users, bypass the
lock, store Windows passwords, or provide a network listener.

## Ownership and authorization

- The regular elevated APP owns signaling, the device identity, DPAPI settings,
  role passwords, remote authorization, and the controller lease.
- `NanoDeskDesktop` runs as LocalSystem and starts a windowless agent in the
  active console session. Agents are assigned to a kill-on-close job; service
  shutdown signals a private SYSTEM-only event first so held inputs are released.
- Separate capture, input, and status named pipes reject remote clients. Pipe
  ACLs admit only SYSTEM and elevated Administrators. Peers also check session,
  token identity/elevation and the SHA-256 of the executable. A mismatched APP
  must update the installed service before using the broker.
- If cross-account token inspection is denied, the APP enables its existing
  debug privilege on a duplicate of its own elevated token for that OS thread
  only, restoring the previous token before returning the thread to Go. It does
  not duplicate a SYSTEM token or enable this privilege on the GUI process token.
- The service image, directory and temporary installation/task files are owned
  by Administrators, with SYSTEM/Administrators write access and Users read/execute.
  Installation refuses reparse paths. The service's control ACL does not grant
  ordinary users custom-control access.
- Broker requests have bounded, versioned JSON envelopes; frame pixels travel
  separately with validated dimensions/length. There are no arbitrary paths,
  process-launch requests, clipboard APIs, or file-transfer APIs in the broker.
- Remote view/standard/admin permissions and leases are still enforced before
  reaching the input proxy. Ctrl+Alt+Del specifically requires the admin role.

## Desktop transitions

Dedicated OS threads bind to `OpenInputDesktop` without calling `SwitchDesktop`.
Capture resources are closed and recreated when the desktop changes; capture
recovery preserves the broker factory. The input thread releases held keys on
desktop transitions, physical input, connection loss and graceful shutdown. The
physical-input hook thread follows the input desktop too. Capture and input use
separate pipes so waiting for a frame does not serialize keyboard input.

On secure desktops the agent prefers GDI capture, falling back to DXGI if
initialization fails. If GDI capture itself fails, the agent remembers that
failure for the current desktop and tries DXGI on reconstruction; a desktop
transition resets that preference. Ordinary desktops retain DXGI first.
GDI drawing is flushed on the capture OS thread before its DIB memory is read.
Backend changes start a new source epoch and request a complete H.264 frame.
The metadata-only desktop probe also reports the backend, capture duration and
a coarse proportion of black pixels. Stream tracing records these measurements
as `capture.broker.gdi` / `capture.broker.dxgi`, without saving pixels.

For Ctrl+Alt+Del, the service calls Windows `SimulateSAS` only when the existing
`SoftwareSASGeneration` policy explicitly permits services. The installer does
not enable or weaken that policy. Environments requiring SAS before sign-in
must configure that policy through their administrator before this shortcut works.

The input broker also carries both X mouse buttons, the extended keypad Enter
identity, and standard application commands (media, browser, microphone and edit
keys). APP authorization and the control lease apply before any request reaches
the broker. Remote locking is a separate Win+L menu command, restricted to full
control; the agent releases held input before asking Windows to lock the console.
Standard-control key filtering rejects Win+L in either key order as well.

## Startup and scope

Installation copies the APP to the trusted Program Files directory and registers
an automatically started LocalSystem service. An optional per-user scheduled task
starts that installed APP at logon with `InteractiveToken` / `HighestAvailable`.
The APP starts hidden in the notification area. No Windows account password is
stored in the task. The APP must remain
running and unattended role passwords must be configured to authorize a new
remote connection while locked.

Only the active physical console session is covered. Logged-off operation,
multi-session/RDP hosting, and carrying a device identity across Windows accounts
are outside this version's scope. Uninstall removes the service registration,
retaining the installed APP, user state and independent startup preference.

CLI modes used by the installer and diagnostics:

```
NanoDesk-App.exe --install-desktop-service
NanoDesk-App.exe --remove-desktop-service
NanoDesk-App.exe --desktop-probe
```

The probe checks broker identity and reads one frame into memory; it prints only
metadata, never pixels or input. Installing/removing the service needs an elevated
Windows process. The probe should run under the same interactive user/session as
the APP. Actual lock/unlock and service lifecycle acceptance still require an
administrator-enabled Windows test; unit/transport tests do not substitute for it.
