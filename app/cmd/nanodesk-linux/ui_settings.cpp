//go:build linux && !android && cgo

#include "ui_state.h"
#include <cstdio>
#include <cstdlib>

static std::string json_escape(const std::string& s) {
    std::string out;
    out.reserve(s.size() + 8);
    for (char c : s) {
        if (c == '"' || c == '\\') { out.push_back('\\'); out.push_back(c); }
        else if (c == '\n') out += "\\n";
        else if (c == '\r') out += "\\r";
        else out.push_back(c);
    }
    return out;
}

static bool extract_json_str(const std::string& j, const char* key, std::string& out) {
    std::string pat = std::string("\"") + key + "\":\"";
    size_t pos = j.find(pat);
    if (pos == std::string::npos) return false;
    pos += pat.size();
    std::string val;
    for (; pos < j.size(); pos++) {
        char c = j[pos];
        if (c == '\\' && pos + 1 < j.size()) {
            pos++;
            val.push_back(j[pos]);
        } else if (c == '"') {
            break;
        } else {
            val.push_back(c);
        }
    }
    out = val;
    return true;
}

static bool extract_json_bool(const std::string& j, const char* key, bool& out) {
    std::string pat = std::string("\"") + key + "\":";
    size_t pos = j.find(pat);
    if (pos == std::string::npos) return false;
    pos += pat.size();
    if (j.compare(pos, 4, "true") == 0) { out = true; return true; }
    if (j.compare(pos, 5, "false") == 0) { out = false; return true; }
    return false;
}

static bool extract_json_num(const std::string& j, const char* key, std::string& out) {
    std::string pat = std::string("\"") + key + "\":";
    size_t pos = j.find(pat);
    if (pos == std::string::npos) return false;
    pos += pat.size();
    size_t end = pos;
    while (end < j.size() && (j[end] >= '0' && j[end] <= '9')) end++;
    if (end > pos) { out = j.substr(pos, end - pos); return true; }
    return false;
}

void ND_LuiSetSettingsJSON(const char* json_str) {
    if (!json_str) return;
    std::lock_guard<std::mutex> lk(g.mu);
    std::string j(json_str);
    extract_json_str(j, "server", g.cfgServer);
    extract_json_str(j, "ca_file", g.cfgCA);
    extract_json_str(j, "view_password", g.cfgViewPwd);
    extract_json_str(j, "standard_password", g.cfgStdPwd);
    extract_json_str(j, "admin_password", g.cfgAdminPwd);
    extract_json_num(j, "upload_gib", g.cfgUploadGiB);
    extract_json_num(j, "global_mcp_port", g.cfgGlobalPort);
    extract_json_num(j, "session_mcp_port", g.cfgSessionPort);
    extract_json_bool(j, "unattended", g.cfgUnattended);
    extract_json_bool(j, "clipboard", g.cfgClipboard);
    extract_json_bool(j, "relay_only", g.cfgRelayOnly);
    extract_json_bool(j, "relay_tls_only", g.cfgRelayTLSOnly);
    extract_json_bool(j, "full_remote_auth", g.cfgFullRemoteAuth);
    extract_json_bool(j, "mcp_auto_resume_heartbeat", g.cfgAutoResumeHB);
}

void render_settings_page() {
    int cardW = 720;
    int cx = (g.winW - cardW) / 2;
    int y0 = 64 - g.settingsScroll;

    fill_rect({cx, y0, cardW, 760}, COL_PAPER);
    draw_rect({cx, y0, cardW, 760}, COL_EDGE);

    draw_text(g.fontTitle, "伺服器、被控權限與進階設定", cx + 24, y0 + 18, COL_INK);

    int xL = cx + 24, xR = cx + 372, colW = 324;
    draw_text(g.fontSmall, "伺服器網址", xL, y0 + 58, COL_MUTED);
    draw_input({xL, y0 + 78, colW, 34}, g.cfgServer, "https://host:port", g.focusField == 2, false);

    draw_text(g.fontSmall, "CA 憑證路徑 (PEM)", xR, y0 + 58, COL_MUTED);
    draw_input({xR, y0 + 78, colW, 34}, g.cfgCA, "/path/to/ca.crt", g.focusField == 3, false);

    draw_checkbox({xL, y0 + 124, 240, 28}, "啟用無人值守密碼驗證", g.cfgUnattended);
    draw_checkbox({xR, y0 + 124, 240, 28}, "預設啟用雙向剪貼簿", g.cfgClipboard);

    draw_text(g.fontSmall, "僅觀看密碼", xL, y0 + 162, COL_MUTED);
    draw_input({xL, y0 + 182, 200, 34}, g.cfgViewPwd, "選填", g.focusField == 4, true);

    draw_text(g.fontSmall, "標準控制密碼", cx + 248, y0 + 162, COL_MUTED);
    draw_input({cx + 248, y0 + 182, 200, 34}, g.cfgStdPwd, "選填", g.focusField == 5, true);

    draw_text(g.fontSmall, "完全控制密碼", cx + 472, y0 + 162, COL_MUTED);
    draw_input({cx + 472, y0 + 182, 224, 34}, g.cfgAdminPwd, "選填", g.focusField == 6, true);

    draw_checkbox({xL, y0 + 230, 200, 28}, "僅限中繼連線 (RelayOnly)", g.cfgRelayOnly);
    draw_checkbox({cx + 260, y0 + 230, 200, 28}, "中繼僅限 TLS", g.cfgRelayTLSOnly);
    draw_text(g.fontSmall, "上傳上限 (GiB)", cx + 490, y0 + 234, COL_MUTED);
    draw_input({cx + 600, y0 + 228, 96, 32}, g.cfgUploadGiB, "1", g.focusField == 7, false);

    // MCP Section
    draw_text(g.font, "MCP 遠端自動化設定", xL, y0 + 276, COL_INK);
    draw_checkbox({xL, y0 + 306, 260, 28}, "完整遠端 AI 授權模式 (FullRemoteAuth)", g.cfgFullRemoteAuth);
    draw_checkbox({xR, y0 + 306, 280, 28}, "重連自動延續 AI 授權心跳", g.cfgAutoResumeHB);

    draw_text(g.fontSmall, "Global MCP 連接埠", xL, y0 + 344, COL_MUTED);
    draw_input({xL, y0 + 364, 150, 32}, g.cfgGlobalPort, "27910", g.focusField == 8, false);
    draw_text(g.fontSmall, "Session MCP 連接埠", cx + 210, y0 + 344, COL_MUTED);
    draw_input({cx + 210, y0 + 364, 150, 32}, g.cfgSessionPort, "27911", g.focusField == 9, false);
    draw_button({cx + 420, y0 + 364, 180, 32}, "解除 AI 緊急停止鎖定", false, COL_AMBER);

    // Profile / QR Section
    draw_text(g.font, "設定檔匯出／匯入與 QR Code", xL, y0 + 416, COL_INK);
    draw_input({xL, y0 + 444, 420, 34}, g.cfgProfilePath, "/path/to/profile.ndprofile 或 NDPROFILE:...", g.focusField == 10, false);
    draw_checkbox({cx + 460, y0 + 447, 220, 28}, "分享包含 Access Key", g.cfgShareKey);
    draw_button({xL, y0 + 490, 140, 34}, "匯出設定檔", false);
    draw_button({xL + 152, y0 + 490, 140, 34}, "匯入設定檔", false);
    draw_button({xL + 304, y0 + 490, 160, 34}, "顯示分享 QR Code", false);

    // System & Actions
    draw_checkbox({xL, y0 + 544, 240, 28}, "登入時自動啟動 (XDG Autostart)", g.autostart);
    draw_button({xL, y0 + 592, 160, 42}, "儲存設定", true);
    draw_button({cx + cardW - 184, y0 + 592, 160, 42}, "完整退出程式", false, COL_RED);

    // QR Modal
    if (g.qrOpen && g.qrSize > 0) {
        int mw = 380, mh = 430;
        int qx = (g.winW - mw) / 2, qy = (g.winH - mh) / 2;
        fill_rect({qx, qy, mw, mh}, COL_PAPER);
        draw_rect({qx, qy, mw, mh}, COL_BLUE);
        draw_text(g.font, "掃描 QR Code 分享連線設定", qx + 20, qy + 16, COL_INK);

        int cell = std::max(2, 280 / g.qrSize);
        int qdim = cell * g.qrSize;
        int ox = qx + (mw - qdim) / 2, oy = qy + 52;
        fill_rect({ox - 8, oy - 8, qdim + 16, qdim + 16}, COL_WHITE);
        for (int r = 0; r < g.qrSize; r++) {
            for (int c = 0; c < g.qrSize; c++) {
                size_t idx = (size_t)r * (size_t)g.qrSize + (size_t)c;
                if (idx < g.qrMatrix.size() && g.qrMatrix[idx] == '1') {
                    fill_rect({ox + c * cell, oy + r * cell, cell, cell}, COL_INK);
                }
            }
        }
        draw_text(g.fontSmall, g.qrSummary, qx + 20, qy + 346, COL_MUTED);
        draw_button({qx + (mw - 120) / 2, qy + 378, 120, 36}, "關閉", true);
    }
}

int handle_settings_click(int mx, int my, NDLuiEvent* out) {
    if (g.qrOpen) {
        int mw = 380, mh = 430;
        int qx = (g.winW - mw) / 2, qy = (g.winH - mh) / 2;
        if (pt_in(mx, my, {qx + (mw - 120) / 2, qy + 378, 120, 36})) {
            g.qrOpen = false;
        }
        return 0;
    }

    int cardW = 720, cx = (g.winW - cardW) / 2, y0 = 64 - g.settingsScroll;
    int xL = cx + 24, xR = cx + 372, colW = 324;

    if (pt_in(mx, my, {xL, y0 + 78, colW, 34})) { g.focusField = 2; return 0; }
    if (pt_in(mx, my, {xR, y0 + 78, colW, 34})) { g.focusField = 3; return 0; }
    if (pt_in(mx, my, {xL, y0 + 124, 240, 28})) { g.cfgUnattended = !g.cfgUnattended; return 0; }
    if (pt_in(mx, my, {xR, y0 + 124, 240, 28})) { g.cfgClipboard = !g.cfgClipboard; return 0; }
    if (pt_in(mx, my, {xL, y0 + 182, 200, 34})) { g.focusField = 4; return 0; }
    if (pt_in(mx, my, {cx + 248, y0 + 182, 200, 34})) { g.focusField = 5; return 0; }
    if (pt_in(mx, my, {cx + 472, y0 + 182, 224, 34})) { g.focusField = 6; return 0; }
    if (pt_in(mx, my, {xL, y0 + 230, 200, 28})) { g.cfgRelayOnly = !g.cfgRelayOnly; return 0; }
    if (pt_in(mx, my, {cx + 260, y0 + 230, 200, 28})) { g.cfgRelayTLSOnly = !g.cfgRelayTLSOnly; return 0; }
    if (pt_in(mx, my, {cx + 600, y0 + 228, 96, 32})) { g.focusField = 7; return 0; }
    if (pt_in(mx, my, {xL, y0 + 306, 260, 28})) { g.cfgFullRemoteAuth = !g.cfgFullRemoteAuth; return 0; }
    if (pt_in(mx, my, {xR, y0 + 306, 280, 28})) { g.cfgAutoResumeHB = !g.cfgAutoResumeHB; return 0; }
    if (pt_in(mx, my, {xL, y0 + 364, 150, 32})) { g.focusField = 8; return 0; }
    if (pt_in(mx, my, {cx + 210, y0 + 364, 150, 32})) { g.focusField = 9; return 0; }
    if (pt_in(mx, my, {cx + 420, y0 + 364, 180, 32})) { out->kind = 28; return 1; }
    if (pt_in(mx, my, {xL, y0 + 444, 420, 34})) { g.focusField = 10; return 0; }
    if (pt_in(mx, my, {cx + 460, y0 + 447, 220, 28})) { g.cfgShareKey = !g.cfgShareKey; return 0; }
    if (pt_in(mx, my, {xL, y0 + 490, 140, 34})) {
        out->kind = 29; out->a = g.cfgShareKey ? 1 : 0;
        snprintf(out->text, sizeof(out->text), "%s", g.cfgProfilePath.c_str());
        return 1;
    }
    if (pt_in(mx, my, {xL + 152, y0 + 490, 140, 34})) {
        out->kind = 30;
        snprintf(out->text, sizeof(out->text), "%s", g.cfgProfilePath.c_str());
        return 1;
    }
    if (pt_in(mx, my, {xL + 304, y0 + 490, 160, 34})) {
        out->kind = 31; out->a = g.cfgShareKey ? 1 : 0;
        return 1;
    }
    if (pt_in(mx, my, {xL, y0 + 544, 240, 28})) {
        g.autostart = !g.autostart;
        out->kind = 13; out->a = g.autostart ? 1 : 0;
        return 1;
    }
    if (pt_in(mx, my, {xL, y0 + 592, 160, 42})) {
        out->kind = 4;
        long gib = std::max(1L, strtol(g.cfgUploadGiB.c_str(), nullptr, 10));
        long gp = strtol(g.cfgGlobalPort.c_str(), nullptr, 10); if (gp <= 0) gp = 27910;
        long sp = strtol(g.cfgSessionPort.c_str(), nullptr, 10); if (sp <= 0) sp = 27911;
        snprintf(out->text, sizeof(out->text),
            "{\"server\":\"%s\",\"ca_file\":\"%s\",\"unattended\":%s,\"clipboard\":%s,"
            "\"view_password\":\"%s\",\"standard_password\":\"%s\",\"admin_password\":\"%s\","
            "\"relay_only\":%s,\"relay_tls_only\":%s,\"upload_gib\":%ld,"
            "\"full_remote_auth\":%s,\"mcp_auto_resume_heartbeat\":%s,"
            "\"global_mcp_port\":%ld,\"session_mcp_port\":%ld}",
            json_escape(g.cfgServer).c_str(), json_escape(g.cfgCA).c_str(),
            g.cfgUnattended ? "true" : "false", g.cfgClipboard ? "true" : "false",
            json_escape(g.cfgViewPwd).c_str(), json_escape(g.cfgStdPwd).c_str(), json_escape(g.cfgAdminPwd).c_str(),
            g.cfgRelayOnly ? "true" : "false", g.cfgRelayTLSOnly ? "true" : "false", gib,
            g.cfgFullRemoteAuth ? "true" : "false", g.cfgAutoResumeHB ? "true" : "false", gp, sp);
        return 1;
    }
    if (pt_in(mx, my, {cx + cardW - 184, y0 + 592, 160, 42})) {
        out->kind = 1;
        return 1;
    }
    return 0;
}
