#ifndef NANODESK_LINUX_GUI_UI_H
#define NANODESK_LINUX_GUI_UI_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    int kind;
    int a;
    int b;
    double x;
    double y;
    char session[64];
    char text[1024];
} NDLuiEvent;

// Event kinds:
// 1  = quit
// 2  = connect (text = targetID|password)
// 3  = disconnect (session = sid)
// 4  = save_settings (text = json settings)
// 5  = mouse_move (session = sid, x, y normalized 0..1)
// 6  = mouse_button (session = sid, a = button 0..4, b = down 0/1)
// 7  = mouse_wheel (session = sid, a = dx, b = dy in 120 units)
// 8  = key (session = sid, a = down 0/1, text = DOM KeyboardEvent.code)
// 9  = type_text (session = sid, text = UTF-8)
// 10 = toggle_audio (session = sid, a = 0/1)
// 11 = switch_monitor (session = sid, a = next monitor index)
// 12 = toggle_clipboard (session = sid, a = 0/1)
// 13 = toggle_autostart (a = 0/1)
// 14 = copy_local_id
// 15 = approval_decision (session = sid, a = role 0..3, text = reqID)
// 16 = disconnect_inbound (session = sid)
// 17 = history_connect (text = server|id|password)
// 18 = history_delete (text = server|id)
// 19 = send_files (session = sid, text = newline-separated paths)
// 20 = cancel_files (session = sid)
// 21 = paste_clipboard (session = sid)
// 22 = send_chat (session = sid, text = message)
// 23 = laser_move (session = sid, x, y)
// 24 = lock_desktop (session = sid)
// 25 = mcp_toggle (session = sid, a = mode 0..3)
// 26 = mcp_approve (session = sid, a = allow 0/1)
// 27 = mcp_stop (session = sid)
// 28 = mcp_emergency_unlock
// 29 = profile_export (a = includeKey 0/1, text = path)
// 30 = profile_import (text = path_or_ndprofile)
// 31 = profile_qr (a = includeKey 0/1)

int ND_LuiInit(void);
void ND_LuiShutdown(void);
int ND_LuiPoll(NDLuiEvent* out);
void ND_LuiSetLocalID(const char* id);
void ND_LuiSetStatus(const char* status);
void ND_LuiSetAutostart(int enabled);
void ND_LuiSetSettingsJSON(const char* json_str);

// Inbound & Approval
void ND_LuiInboundBegin(void);
void ND_LuiInboundAdd(const char* sid, const char* device, const char* role, int controller);
void ND_LuiInboundEnd(void);
void ND_LuiShowApproval(const char* sid, const char* req_id, const char* identity);
void ND_LuiCloseApproval(const char* sid);

// History
void ND_LuiHistoryBegin(void);
void ND_LuiHistoryAdd(const char* server, const char* id, const char* password, int has_wallpaper);
void ND_LuiHistoryEnd(void);

// Tabs & Remote
void ND_LuiOpenTab(const char* sid, const char* title);
void ND_LuiSetTabStatus(const char* sid, const char* status);
void ND_LuiSetTabFileStatus(const char* sid, const char* status);
void ND_LuiSetTabControl(const char* sid, int is_controller, int local_active);
void ND_LuiSetTabMonitors(const char* sid, int current, int count);
void ND_LuiSetTabClipboard(const char* sid, int enabled);
void ND_LuiCloseTab(const char* sid);
int ND_LuiRenderFrame(const char* sid, const uint8_t* annexb, int len);

// Chat, Laser, MCP & QR
void ND_LuiChatAdd(const char* sid, const char* text, int local);
void ND_LuiSetLaser(const char* sid, const char* id, const char* name, const char* color, double x, double y);
void ND_LuiSetMCP(const char* sid, const char* mode_label, const char* detail, int enabled, int pending_grant, int busy);
void ND_LuiSetMCPJobs(const char* sid, const char* summary);
void ND_LuiShowQR(const char* matrix, int size, const char* summary);

#ifdef __cplusplus
}
#endif

#endif
