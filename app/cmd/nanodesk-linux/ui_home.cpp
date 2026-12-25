//go:build linux && !android && cgo

#include "ui_state.h"
#include <cstdio>

void render_home_page() {
    int leftW = 460;
    int lx = 28;
    int ly = 68;

    // Left Card: Local Identity + Connect Form + Inbound
    fill_rect({lx, ly, leftW, 330}, COL_PAPER);
    draw_rect({lx, ly, leftW, 330}, COL_EDGE);

    draw_text(g.fontSmall, "本機裝置 ID", lx + 20, ly + 18, COL_MUTED);
    draw_text(g.fontTitle, g.localID, lx + 20, ly + 40, COL_INK);
    draw_button({lx + leftW - 108, ly + 36, 88, 30}, "複製 ID", false);
    draw_text(g.fontSmall, g.localStatus, lx + 20, ly + 74, COL_MUTED);

    draw_text(g.fontSmall, "遠端裝置 ID", lx + 20, ly + 108, COL_MUTED);
    draw_input({lx + 20, ly + 130, leftW - 40, 36}, g.targetID, "輸入 10 碼裝置 ID", g.focusField == 0, false);

    draw_text(g.fontSmall, "連線密碼（若目標需密碼驗證）", lx + 20, ly + 180, COL_MUTED);
    draw_input({lx + 20, ly + 202, leftW - 40, 36}, g.connPass, "選填密碼", g.focusField == 1, true);

    draw_button({lx + 20, ly + 258, leftW - 40, 42}, "連線至遠端桌面", true);

    // Bottom Left: Inbound sessions
    int iy = ly + 346;
    int ih = g.winH - iy - 20;
    fill_rect({lx, iy, leftW, ih}, COL_PAPER);
    draw_rect({lx, iy, leftW, ih}, COL_EDGE);
    char ibTitle[64];
    snprintf(ibTitle, sizeof(ibTitle), "連入工作階段 (%d)", (int)g.inbound.size());
    draw_text(g.font, ibTitle, lx + 16, iy + 12, COL_INK);

    int rowY = iy + 42;
    for (int i = 0; i < (int)g.inbound.size() && rowY + 34 < iy + ih; i++) {
        const InboundItem& it = g.inbound[i];
        std::string line = it.device + " [" + it.role + (it.controller ? " · 主控" : "") + "]";
        draw_text(g.fontSmall, line, lx + 16, rowY + 6, COL_INK);
        draw_button({lx + leftW - 84, rowY, 68, 28}, "斷開", false);
        rowY += 36;
    }

    // Right Pane: History computers
    int rx = lx + leftW + 20;
    int rw = g.winW - rx - 28;
    int rh = g.winH - ly - 20;
    fill_rect({rx, ly, rw, rh}, COL_PAPER);
    draw_rect({rx, ly, rw, rh}, COL_EDGE);
    draw_text(g.font, "最近連線電腦", rx + 20, ly + 14, COL_INK);

    int hy = ly + 48;
    for (int i = 0; i < (int)g.history.size() && hy + 48 < ly + rh; i++) {
        const HistoryItem& h = g.history[i];
        fill_rect({rx + 16, hy, rw - 32, 42}, COL_SHELL);
        draw_rect({rx + 16, hy, rw - 32, 42}, COL_EDGE);
        std::string label = h.id + (h.password.empty() ? "" : " (已記密碼)");
        draw_text(g.font, label, rx + 28, hy + 11, COL_INK);
        draw_button({rx + rw - 176, hy + 6, 72, 30}, "連線", true);
        draw_button({rx + rw - 96, hy + 6, 64, 30}, "移除", false);
        hy += 50;
    }

    // Approval Modal Overlay (if any incoming request)
    if (!g.approvals.empty()) {
        const ApprovalReq& req = g.approvals.front();
        int mw = 480, mh = 210;
        int mx = (g.winW - mw) / 2, my = (g.winH - mh) / 2;
        fill_rect({mx, my, mw, mh}, COL_PAPER);
        draw_rect({mx, my, mw, mh}, COL_BLUE);
        draw_text(g.fontTitle, "收到遠端連線請求", mx + 24, my + 20, COL_INK);
        draw_text(g.font, req.identity, mx + 24, my + 60, COL_MUTED);
        draw_text(g.fontSmall, "請選擇授權角色：", mx + 24, my + 100, COL_INK);

        draw_button({mx + 20, my + 142, 92, 38}, "拒絕", false, COL_RED);
        draw_button({mx + 122, my + 142, 96, 38}, "僅觀看", false);
        draw_button({mx + 228, my + 142, 108, 38}, "標準控制", true);
        draw_button({mx + 346, my + 142, 114, 38}, "完全控制", true, COL_GREEN);
    }
}

int handle_home_click(int mx, int my, NDLuiEvent* out) {
    // Check approval modal first
    if (!g.approvals.empty()) {
        const ApprovalReq req = g.approvals.front();
        int mw = 480, mh = 210;
        int ax = (g.winW - mw) / 2, ay = (g.winH - mh) / 2;
        int role = -1;
        if (pt_in(mx, my, {ax + 20, ay + 142, 92, 38})) role = 0;
        else if (pt_in(mx, my, {ax + 122, ay + 142, 96, 38})) role = 1;
        else if (pt_in(mx, my, {ax + 228, ay + 142, 108, 38})) role = 2;
        else if (pt_in(mx, my, {ax + 346, ay + 142, 114, 38})) role = 3;
        if (role >= 0) {
            snprintf(out->session, sizeof(out->session), "%s", req.sid.c_str());
            out->kind = 15;
            out->a = role;
            snprintf(out->text, sizeof(out->text), "%s", req.reqID.c_str());
            g.approvals.erase(g.approvals.begin());
            return 1;
        }
        return 0;
    }

    int leftW = 460, lx = 28, ly = 68;
    if (pt_in(mx, my, {lx + leftW - 108, ly + 36, 88, 30})) {
        out->kind = 14;
        return 1;
    }
    if (pt_in(mx, my, {lx + 20, ly + 130, leftW - 40, 36})) { g.focusField = 0; return 0; }
    if (pt_in(mx, my, {lx + 20, ly + 202, leftW - 40, 36})) { g.focusField = 1; return 0; }
    if (pt_in(mx, my, {lx + 20, ly + 258, leftW - 40, 42})) {
        out->kind = 2;
        snprintf(out->text, sizeof(out->text), "%s|%s", g.targetID.c_str(), g.connPass.c_str());
        return 1;
    }

    // Inbound disconnect buttons
    int iy = ly + 346, ih = g.winH - iy - 20, rowY = iy + 42;
    for (int i = 0; i < (int)g.inbound.size() && rowY + 34 < iy + ih; i++) {
        if (pt_in(mx, my, {lx + leftW - 84, rowY, 68, 28})) {
            snprintf(out->session, sizeof(out->session), "%s", g.inbound[i].sid.c_str());
            out->kind = 16;
            return 1;
        }
        rowY += 36;
    }

    // History list buttons
    int rx = lx + leftW + 20, rw = g.winW - rx - 28, rh = g.winH - ly - 20, hy = ly + 48;
    for (int i = 0; i < (int)g.history.size() && hy + 48 < ly + rh; i++) {
        const HistoryItem& h = g.history[i];
        if (pt_in(mx, my, {rx + rw - 176, hy + 6, 72, 30})) {
            out->kind = 17;
            snprintf(out->text, sizeof(out->text), "%s|%s|%s", h.server.c_str(), h.id.c_str(), h.password.c_str());
            return 1;
        }
        if (pt_in(mx, my, {rx + rw - 96, hy + 6, 64, 30})) {
            out->kind = 18;
            snprintf(out->text, sizeof(out->text), "%s|%s", h.server.c_str(), h.id.c_str());
            return 1;
        }
        hy += 50;
    }
    return 0;
}
