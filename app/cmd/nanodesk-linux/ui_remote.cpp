//go:build linux && !android && cgo

#include "ui_state.h"
#include <algorithm>
#include <cstdio>
#include <cstring>

static const char* scancode_to_dom(SDL_Scancode sc) {
    if (sc >= SDL_SCANCODE_A && sc <= SDL_SCANCODE_Z) {
        static char buf[8];
        snprintf(buf, sizeof(buf), "Key%c", 'A' + (sc - SDL_SCANCODE_A));
        return buf;
    }
    if (sc >= SDL_SCANCODE_1 && sc <= SDL_SCANCODE_9) {
        static char buf[10];
        snprintf(buf, sizeof(buf), "Digit%c", '1' + (sc - SDL_SCANCODE_1));
        return buf;
    }
    if (sc == SDL_SCANCODE_0) return "Digit0";
    if (sc >= SDL_SCANCODE_F1 && sc <= SDL_SCANCODE_F12) {
        static char buf[8];
        snprintf(buf, sizeof(buf), "F%d", 1 + (sc - SDL_SCANCODE_F1));
        return buf;
    }
    switch (sc) {
        case SDL_SCANCODE_RETURN: return "Enter";
        case SDL_SCANCODE_ESCAPE: return "Escape";
        case SDL_SCANCODE_BACKSPACE: return "Backspace";
        case SDL_SCANCODE_TAB: return "Tab";
        case SDL_SCANCODE_SPACE: return "Space";
        case SDL_SCANCODE_CAPSLOCK: return "CapsLock";
        case SDL_SCANCODE_LSHIFT: return "ShiftLeft";
        case SDL_SCANCODE_RSHIFT: return "ShiftRight";
        case SDL_SCANCODE_LCTRL: return "ControlLeft";
        case SDL_SCANCODE_RCTRL: return "ControlRight";
        case SDL_SCANCODE_LALT: return "AltLeft";
        case SDL_SCANCODE_RALT: return "AltRight";
        case SDL_SCANCODE_LGUI: return "MetaLeft";
        case SDL_SCANCODE_RGUI: return "MetaRight";
        case SDL_SCANCODE_INSERT: return "Insert";
        case SDL_SCANCODE_DELETE: return "Delete";
        case SDL_SCANCODE_HOME: return "Home";
        case SDL_SCANCODE_END: return "End";
        case SDL_SCANCODE_PAGEUP: return "PageUp";
        case SDL_SCANCODE_PAGEDOWN: return "PageDown";
        case SDL_SCANCODE_LEFT: return "ArrowLeft";
        case SDL_SCANCODE_UP: return "ArrowUp";
        case SDL_SCANCODE_RIGHT: return "ArrowRight";
        case SDL_SCANCODE_DOWN: return "ArrowDown";
        case SDL_SCANCODE_MINUS: return "Minus";
        case SDL_SCANCODE_EQUALS: return "Equal";
        case SDL_SCANCODE_LEFTBRACKET: return "BracketLeft";
        case SDL_SCANCODE_RIGHTBRACKET: return "BracketRight";
        case SDL_SCANCODE_BACKSLASH: return "Backslash";
        case SDL_SCANCODE_SEMICOLON: return "Semicolon";
        case SDL_SCANCODE_APOSTROPHE: return "Quote";
        case SDL_SCANCODE_GRAVE: return "Backquote";
        case SDL_SCANCODE_COMMA: return "Comma";
        case SDL_SCANCODE_PERIOD: return "Period";
        case SDL_SCANCODE_SLASH: return "Slash";
        default: return "";
    }
}

void render_remote_page() {
    if (g.activeTab < 0 || g.activeTab >= (int)g.tabs.size()) return;
    RemoteTab& t = g.tabs[g.activeTab];

    // Toolbar buttons (right-aligned before 設定 at winW-104)
    if (t.monCount > 1) {
        char mbuf[32];
        snprintf(mbuf, sizeof(mbuf), "螢幕%d/%d", t.curMon + 1, t.monCount);
        draw_button({g.winW - 576, 8, 66, 32}, mbuf, false);
    }
    draw_button({g.winW - 504, 8, 68, 32}, t.clipOn ? "剪貼:開" : "剪貼:關", t.clipOn);
    draw_button({g.winW - 432, 8, 48, 32}, "貼上", false);
    draw_button({g.winW - 380, 8, 66, 32}, t.audioOn ? "音訊:開" : "音訊:關", t.audioOn);
    draw_button({g.winW - 310, 8, 52, 32}, "雷射", t.laserOn);
    draw_button({g.winW - 254, 8, 52, 32}, "對話", t.chatOpen);
    draw_button({g.winW - 198, 8, 46, 32}, t.mcpLabel, t.mcpEnabled != 0, t.mcpPendingGrant ? COL_AMBER : SDL_Color{0,0,0,0});
    draw_button({g.winW - 148, 8, 40, 32}, "鎖定", false);

    // Upload pending texture on main thread
    if (t.pendingDirty && t.pendingW > 0 && t.pendingH > 0) {
        if (!t.tex || t.texW != t.pendingW || t.texH != t.pendingH) {
            if (t.tex) sdl.DestroyTexture(t.tex);
            t.tex = sdl.CreateTexture(g.ren, SDL_PIXELFORMAT_IYUV, SDL_TEXTUREACCESS_STREAMING, t.pendingW, t.pendingH);
            t.texW = t.pendingW;
            t.texH = t.pendingH;
        }
        if (t.tex) {
            sdl.UpdateYUVTexture(t.tex, nullptr,
                t.pendingY.data(), t.pendingW,
                t.pendingU.data(), t.pendingW / 2,
                t.pendingV.data(), t.pendingW / 2);
        }
        t.pendingDirty = false;
    }

    int sideW = (t.chatOpen || t.mcpOpen) ? 300 : 0;
    SDL_Rect area = {0, 48, std::max(1, g.winW - sideW), std::max(1, g.winH - 48)};
    fill_rect(area, COL_CANVAS);

    if (t.tex && t.texW > 0 && t.texH > 0) {
        double scale = std::min((double)area.w / t.texW, (double)area.h / t.texH);
        int dw = std::max(1, (int)(t.texW * scale));
        int dh = std::max(1, (int)(t.texH * scale));
        g.canvasDst = {area.x + (area.w - dw) / 2, area.y + (area.h - dh) / 2, dw, dh};
        sdl.RenderCopy(g.ren, t.tex, nullptr, &g.canvasDst);
    } else {
        g.canvasDst = area;
        draw_text(g.font, t.status.empty() ? "正在等待遠端 H.264 影像..." : t.status, 32, 80, COL_WHITE);
    }

    // Laser pointer overlay
    if (t.hasLaser && g.canvasDst.w > 0 && g.canvasDst.h > 0) {
        int lx = g.canvasDst.x + (int)(t.laserX * g.canvasDst.w);
        int ly = g.canvasDst.y + (int)(t.laserY * g.canvasDst.h);
        fill_rect({lx - 6, ly - 6, 12, 12}, COL_RED);
        if (!t.laserName.empty()) draw_text(g.fontSmall, t.laserName, lx + 10, ly - 8, COL_RED);
    }

    // Status / file transfer bar at bottom of canvas
    if (!t.fileStatus.empty() || t.localActive || !t.isController) {
        std::string bar = t.fileStatus;
        if (t.localActive) bar = "被控端本機操作中　" + bar;
        else if (!t.isController) bar = "目前為協同觀看模式　" + bar;
        fill_rect({8, g.winH - 36, std::min(560, area.w - 16), 28}, {32, 38, 46, 220});
        draw_text(g.fontSmall, bar, 16, g.winH - 30, COL_WHITE);
        if (!t.fileStatus.empty()) {
            draw_button({std::min(480, area.w - 92), g.winH - 34, 72, 24}, "取消傳輸", false, COL_RED);
        }
    }

    // Right Side Panel (Chat / MCP)
    if (sideW > 0) {
        int sx = g.winW - sideW;
        fill_rect({sx, 48, sideW, g.winH - 48}, COL_PAPER);
        sdl.SetRenderDrawColor(g.ren, COL_EDGE.r, COL_EDGE.g, COL_EDGE.b, 255);
        sdl.RenderDrawLine(g.ren, sx, 48, sx, g.winH);

        if (t.mcpOpen) {
            draw_text(g.font, "AI / MCP 控制面板", sx + 14, 62, COL_INK);
            draw_text(g.fontSmall, t.mcpDetail.empty() ? "狀態：" + t.mcpLabel : t.mcpDetail, sx + 14, 90, COL_MUTED);
            draw_button({sx + 14, 122, 84, 30}, "關閉 AI", t.mcpEnabled == 0);
            draw_button({sx + 104, 122, 88, 30}, "單次授權", t.mcpEnabled == 1);
            draw_button({sx + 198, 122, 88, 30}, "持續授權", t.mcpEnabled == 2);
            if (t.mcpPendingGrant) {
                draw_button({sx + 14, 162, 130, 32}, "核准 AI 請求", true, COL_GREEN);
                draw_button({sx + 152, 162, 134, 32}, "拒絕 AI 請求", false, COL_RED);
            } else if (t.mcpBusy) {
                draw_button({sx + 14, 162, 272, 32}, "緊急停止執行中任務", true, COL_RED);
            }
            if (!t.mcpJobs.empty()) {
                draw_text(g.fontSmall, t.mcpJobs, sx + 14, 210, COL_INK);
            }
        } else if (t.chatOpen) {
            draw_text(g.font, "即時對話", sx + 14, 62, COL_INK);
            int cy = 94;
            int maxLines = (g.winH - 160) / 22;
            int start = std::max(0, (int)t.chatLines.size() - maxLines);
            for (int i = start; i < (int)t.chatLines.size(); i++) {
                std::string prefix = t.chatLines[i].local ? "我: " : "對方: ";
                draw_text(g.fontSmall, prefix + t.chatLines[i].text, sx + 14, cy, t.chatLines[i].local ? COL_BLUE : COL_INK);
                cy += 22;
            }
            draw_input({sx + 14, g.winH - 52, sideW - 94, 36}, t.chatInput, "輸入訊息...", g.focusField == 11, false);
            draw_button({sx + sideW - 74, g.winH - 52, 60, 36}, "送出", true);
        }
    }
}

int handle_remote_toolbar_click(int mx, int my, NDLuiEvent* out) {
    if (g.activeTab < 0 || g.activeTab >= (int)g.tabs.size()) return 0;
    RemoteTab& t = g.tabs[g.activeTab];
    snprintf(out->session, sizeof(out->session), "%s", t.sid.c_str());

    if (t.monCount > 1 && pt_in(mx, my, {g.winW - 576, 8, 66, 32})) {
        t.curMon = (t.curMon + 1) % t.monCount;
        out->kind = 11; out->a = t.curMon; return 1;
    }
    if (pt_in(mx, my, {g.winW - 504, 8, 68, 32})) {
        t.clipOn = !t.clipOn;
        out->kind = 12; out->a = t.clipOn ? 1 : 0; return 1;
    }
    if (pt_in(mx, my, {g.winW - 432, 8, 48, 32})) {
        out->kind = 21; return 1;
    }
    if (pt_in(mx, my, {g.winW - 380, 8, 66, 32})) {
        t.audioOn = !t.audioOn;
        out->kind = 10; out->a = t.audioOn ? 1 : 0; return 1;
    }
    if (pt_in(mx, my, {g.winW - 310, 8, 52, 32})) {
        t.laserOn = !t.laserOn;
        return 0;
    }
    if (pt_in(mx, my, {g.winW - 254, 8, 52, 32})) {
        t.chatOpen = !t.chatOpen;
        if (t.chatOpen) t.mcpOpen = false;
        g.focusField = t.chatOpen ? 11 : -1;
        return 0;
    }
    if (pt_in(mx, my, {g.winW - 198, 8, 46, 32})) {
        t.mcpOpen = !t.mcpOpen;
        if (t.mcpOpen) t.chatOpen = false;
        return 0;
    }
    if (pt_in(mx, my, {g.winW - 148, 8, 40, 32})) {
        out->kind = 24; return 1;
    }
    return 0;
}

int handle_remote_canvas_mouse(const SDL_Event& ev, NDLuiEvent* out) {
    if (g.activeTab < 0 || g.activeTab >= (int)g.tabs.size()) return 0;
    RemoteTab& t = g.tabs[g.activeTab];
    snprintf(out->session, sizeof(out->session), "%s", t.sid.c_str());

    int sideW = (t.chatOpen || t.mcpOpen) ? 300 : 0;
    if (sideW > 0 && ev.type == SDL_MOUSEBUTTONDOWN && ev.button.x >= g.winW - sideW) {
        int sx = g.winW - sideW, mx = ev.button.x, my = ev.button.y;
        if (t.mcpOpen) {
            if (pt_in(mx, my, {sx + 14, 122, 84, 30})) { out->kind = 25; out->a = 0; return 1; }
            if (pt_in(mx, my, {sx + 104, 122, 88, 30})) { out->kind = 25; out->a = 1; return 1; }
            if (pt_in(mx, my, {sx + 198, 122, 88, 30})) { out->kind = 25; out->a = 2; return 1; }
            if (t.mcpPendingGrant && pt_in(mx, my, {sx + 14, 162, 130, 32})) { out->kind = 26; out->a = 1; return 1; }
            if (t.mcpPendingGrant && pt_in(mx, my, {sx + 152, 162, 134, 32})) { out->kind = 26; out->a = 0; return 1; }
            if (!t.mcpPendingGrant && t.mcpBusy && pt_in(mx, my, {sx + 14, 162, 272, 32})) { out->kind = 27; return 1; }
        } else if (t.chatOpen) {
            if (pt_in(mx, my, {sx + 14, g.winH - 52, sideW - 94, 36})) { g.focusField = 11; return 0; }
            if (pt_in(mx, my, {sx + sideW - 74, g.winH - 52, 60, 36}) && !t.chatInput.empty()) {
                out->kind = 22;
                snprintf(out->text, sizeof(out->text), "%s", t.chatInput.c_str());
                t.chatInput.clear();
                return 1;
            }
        }
        return 0;
    }

    if (ev.type == SDL_MOUSEBUTTONDOWN && !t.fileStatus.empty()) {
        int areaW = std::max(1, g.winW - sideW);
        if (pt_in(ev.button.x, ev.button.y, {std::min(480, areaW - 92), g.winH - 34, 72, 24})) {
            out->kind = 20; return 1;
        }
    }

    if (ev.type == SDL_MOUSEBUTTONDOWN || ev.type == SDL_MOUSEBUTTONUP) {
        g.focusField = -1;
        if (t.laserOn) return 0;
        int btn = 0;
        if (ev.button.button == SDL_BUTTON_LEFT) btn = 0;
        else if (ev.button.button == SDL_BUTTON_MIDDLE) btn = 1;
        else if (ev.button.button == SDL_BUTTON_RIGHT) btn = 2;
        else if (ev.button.button == SDL_BUTTON_X1) btn = 3;
        else if (ev.button.button == SDL_BUTTON_X2) btn = 4;
        else return 0;
        out->kind = 6; out->a = btn; out->b = (ev.type == SDL_MOUSEBUTTONDOWN) ? 1 : 0;
        return 1;
    }
    if (ev.type == SDL_MOUSEMOTION && g.canvasDst.w > 0 && g.canvasDst.h > 0) {
        double rx = std::max(0.0, std::min(1.0, (double)(ev.motion.x - g.canvasDst.x) / (double)g.canvasDst.w));
        double ry = std::max(0.0, std::min(1.0, (double)(ev.motion.y - g.canvasDst.y) / (double)g.canvasDst.h));
        out->kind = t.laserOn ? 23 : 5;
        out->x = rx; out->y = ry;
        return 1;
    }
    if (ev.type == SDL_MOUSEWHEEL) {
        out->kind = 7;
        out->a = ev.wheel.x * 120;
        out->b = -ev.wheel.y * 120;
        return 1;
    }
    return 0;
}

int handle_remote_key(const SDL_Event& ev, NDLuiEvent* out) {
    if (g.activeTab < 0 || g.activeTab >= (int)g.tabs.size()) return 0;
    RemoteTab& t = g.tabs[g.activeTab];
    snprintf(out->session, sizeof(out->session), "%s", t.sid.c_str());

    if (ev.type == SDL_TEXTINPUT) {
        bool hasNonASCII = false;
        for (const unsigned char* p = (const unsigned char*)ev.text.text; *p; p++) {
            if (*p >= 0x80) { hasNonASCII = true; break; }
        }
        if (!hasNonASCII) return 0;
        out->kind = 9;
        snprintf(out->text, sizeof(out->text), "%s", ev.text.text);
        return 1;
    }
    if (ev.type == SDL_KEYDOWN || ev.type == SDL_KEYUP) {
        bool down = ev.type == SDL_KEYDOWN;
        if (down && ev.key.keysym.scancode == SDL_SCANCODE_F11) {
            g.fullscreen = !g.fullscreen;
            sdl.SetWindowFullscreen(g.win, g.fullscreen ? SDL_WINDOW_FULLSCREEN_DESKTOP : 0);
            return 0;
        }
        const char* dom = scancode_to_dom(ev.key.keysym.scancode);
        if (dom && dom[0] != '\0') {
            out->kind = 8; out->a = down ? 1 : 0;
            snprintf(out->text, sizeof(out->text), "%s", dom);
            return 1;
        }
    }
    return 0;
}
