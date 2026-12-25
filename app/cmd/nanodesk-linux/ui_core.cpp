//go:build linux && !android && cgo

#include "ui_state.h"
#include <dlfcn.h>
#include <algorithm>
#include <cstdio>
#include <cstring>

SDLAPI sdl;
UIState g;

static void unload_sdl() {
    if (sdl.libTTF) { dlclose(sdl.libTTF); sdl.libTTF = nullptr; }
    if (sdl.libSDL) { dlclose(sdl.libSDL); sdl.libSDL = nullptr; }
}

template <typename T>
static bool sym(void* lib, const char* name, T& out) {
    out = (T)dlsym(lib, name);
    return out != nullptr;
}

static bool load_sdl() {
    if (sdl.libSDL && sdl.libTTF) return true;
    sdl.libSDL = dlopen("libSDL2-2.0.so.0", RTLD_LAZY | RTLD_LOCAL);
    if (!sdl.libSDL) sdl.libSDL = dlopen("libSDL2.so", RTLD_LAZY | RTLD_LOCAL);
    sdl.libTTF = dlopen("libSDL2_ttf-2.0.so.0", RTLD_LAZY | RTLD_LOCAL);
    if (!sdl.libTTF) sdl.libTTF = dlopen("libSDL2_ttf.so", RTLD_LAZY | RTLD_LOCAL);
    if (!sdl.libSDL || !sdl.libTTF) {
        unload_sdl();
        return false;
    }
    bool ok =
        sym(sdl.libSDL, "SDL_Init", sdl.Init) &&
        sym(sdl.libSDL, "SDL_Quit", sdl.Quit) &&
        sym(sdl.libSDL, "SDL_CreateWindow", sdl.CreateWindow) &&
        sym(sdl.libSDL, "SDL_DestroyWindow", sdl.DestroyWindow) &&
        sym(sdl.libSDL, "SDL_ShowWindow", sdl.ShowWindow) &&
        sym(sdl.libSDL, "SDL_HideWindow", sdl.HideWindow) &&
        sym(sdl.libSDL, "SDL_RaiseWindow", sdl.RaiseWindow) &&
        sym(sdl.libSDL, "SDL_GetWindowSize", sdl.GetWindowSize) &&
        sym(sdl.libSDL, "SDL_SetWindowFullscreen", sdl.SetWindowFullscreen) &&
        sym(sdl.libSDL, "SDL_CreateRenderer", sdl.CreateRenderer) &&
        sym(sdl.libSDL, "SDL_DestroyRenderer", sdl.DestroyRenderer) &&
        sym(sdl.libSDL, "SDL_SetRenderDrawColor", sdl.SetRenderDrawColor) &&
        sym(sdl.libSDL, "SDL_RenderFillRect", sdl.RenderFillRect) &&
        sym(sdl.libSDL, "SDL_RenderDrawRect", sdl.RenderDrawRect) &&
        sym(sdl.libSDL, "SDL_RenderDrawLine", sdl.RenderDrawLine) &&
        sym(sdl.libSDL, "SDL_RenderCopy", sdl.RenderCopy) &&
        sym(sdl.libSDL, "SDL_RenderPresent", sdl.RenderPresent) &&
        sym(sdl.libSDL, "SDL_CreateTexture", sdl.CreateTexture) &&
        sym(sdl.libSDL, "SDL_CreateTextureFromSurface", sdl.CreateTextureFromSurface) &&
        sym(sdl.libSDL, "SDL_DestroyTexture", sdl.DestroyTexture) &&
        sym(sdl.libSDL, "SDL_UpdateYUVTexture", sdl.UpdateYUVTexture) &&
        sym(sdl.libSDL, "SDL_FreeSurface", sdl.FreeSurface) &&
        sym(sdl.libSDL, "SDL_StartTextInput", sdl.StartTextInput) &&
        sym(sdl.libSDL, "SDL_StopTextInput", sdl.StopTextInput) &&
        sym(sdl.libSDL, "SDL_WaitEventTimeout", sdl.WaitEventTimeout) &&
        sym(sdl.libSDL, "SDL_EventState", sdl.EventState) &&
        sym(sdl.libSDL, "SDL_free", sdl.free) &&
        sym(sdl.libTTF, "TTF_Init", sdl.TTFInit) &&
        sym(sdl.libTTF, "TTF_Quit", sdl.TTFQuit) &&
        sym(sdl.libTTF, "TTF_OpenFont", sdl.TTFOpenFont) &&
        sym(sdl.libTTF, "TTF_CloseFont", sdl.TTFCloseFont) &&
        sym(sdl.libTTF, "TTF_SizeUTF8", sdl.TTFSizeUTF8) &&
        sym(sdl.libTTF, "TTF_RenderUTF8_Blended", sdl.TTFRenderUTF8Blended);
    if (!ok) {
        unload_sdl();
        return false;
    }
    return true;
}

static TTF_Font* open_first_font(int pt) {
    const char* paths[] = {
        "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
        "/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
        "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
        "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
        "/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
    };
    for (const char* p : paths) {
        TTF_Font* f = sdl.TTFOpenFont(p, pt);
        if (f) return f;
    }
    return nullptr;
}

void fill_rect(SDL_Rect r, SDL_Color c) {
    sdl.SetRenderDrawColor(g.ren, c.r, c.g, c.b, c.a);
    sdl.RenderFillRect(g.ren, &r);
}

void draw_rect(SDL_Rect r, SDL_Color c) {
    sdl.SetRenderDrawColor(g.ren, c.r, c.g, c.b, c.a);
    sdl.RenderDrawRect(g.ren, &r);
}

void draw_text(TTF_Font* f, const std::string& s, int x, int y, SDL_Color c) {
    if (!f || s.empty()) return;
    SDL_Surface* surf = sdl.TTFRenderUTF8Blended(f, s.c_str(), c);
    if (!surf) return;
    SDL_Texture* t = sdl.CreateTextureFromSurface(g.ren, surf);
    if (t) {
        SDL_Rect dst = {x, y, surf->w, surf->h};
        sdl.RenderCopy(g.ren, t, nullptr, &dst);
        sdl.DestroyTexture(t);
    }
    sdl.FreeSurface(surf);
}

void draw_button(SDL_Rect r, const std::string& label, bool primary, SDL_Color bgOverride) {
    SDL_Color bg = bgOverride.a ? bgOverride : (primary ? COL_BLUE : COL_PAPER);
    fill_rect(r, bg);
    if (!primary && bgOverride.a == 0) draw_rect(r, COL_EDGE);
    SDL_Color tc = (primary || bgOverride.a != 0) ? COL_WHITE : COL_INK;
    int tw = 0, th = 0;
    if (g.font && !label.empty()) sdl.TTFSizeUTF8(g.font, label.c_str(), &tw, &th);
    draw_text(g.font, label, r.x + (r.w - tw) / 2, r.y + (r.h - th) / 2, tc);
}

void draw_input(SDL_Rect r, const std::string& val, const std::string& placeholder, bool focused, bool mask) {
    fill_rect(r, COL_PAPER);
    draw_rect(r, focused ? COL_BLUE : COL_EDGE);
    std::string shown = val;
    if (mask && !val.empty()) shown = std::string(val.size(), '*');
    if (shown.empty()) {
        draw_text(g.fontSmall, placeholder, r.x + 10, r.y + (r.h - 16) / 2, COL_MUTED);
    } else {
        if (focused) shown += "|";
        draw_text(g.fontSmall, shown, r.x + 10, r.y + (r.h - 16) / 2, COL_INK);
    }
}

void draw_checkbox(SDL_Rect r, const std::string& label, bool checked) {
    SDL_Rect box = {r.x, r.y + (r.h - 18) / 2, 18, 18};
    fill_rect(box, checked ? COL_BLUE : COL_PAPER);
    draw_rect(box, checked ? COL_BLUE : COL_EDGE);
    if (checked) {
        draw_text(g.fontSmall, "v", box.x + 5, box.y + 1, COL_WHITE);
    }
    draw_text(g.fontSmall, label, r.x + 26, r.y + (r.h - 16) / 2, COL_INK);
}

bool pt_in(int x, int y, SDL_Rect r) {
    return x >= r.x && x < r.x + r.w && y >= r.y && y < r.y + r.h;
}

std::string* focused_string_locked() {
    switch (g.focusField) {
        case 0: return &g.targetID;
        case 1: return &g.connPass;
        case 2: return &g.cfgServer;
        case 3: return &g.cfgCA;
        case 4: return &g.cfgViewPwd;
        case 5: return &g.cfgStdPwd;
        case 6: return &g.cfgAdminPwd;
        case 7: return &g.cfgUploadGiB;
        case 8: return &g.cfgGlobalPort;
        case 9: return &g.cfgSessionPort;
        case 10: return &g.cfgProfilePath;
        case 11:
            if (g.activeTab >= 0 && g.activeTab < (int)g.tabs.size()) return &g.tabs[g.activeTab].chatInput;
            return nullptr;
        default: return nullptr;
    }
}

static int find_tab_locked(const char* sid) {
    if (!sid) return -1;
    for (int i = 0; i < (int)g.tabs.size(); i++) {
        if (g.tabs[i].sid == sid) return i;
    }
    return -1;
}

static void destroy_tab_resources_locked(RemoteTab& t) {
    if (t.tex && sdl.DestroyTexture) { sdl.DestroyTexture(t.tex); t.tex = nullptr; }
    if (t.dec) { ND_LinuxDecDestroy(t.dec); t.dec = nullptr; }
}

static void render_ui() {
    std::lock_guard<std::mutex> lk(g.mu);
    sdl.GetWindowSize(g.win, &g.winW, &g.winH);

    fill_rect({0, 0, g.winW, g.winH}, COL_SHELL);
    fill_rect({0, 0, g.winW, 48}, COL_PAPER);
    sdl.SetRenderDrawColor(g.ren, COL_EDGE.r, COL_EDGE.g, COL_EDGE.b, 255);
    sdl.RenderDrawLine(g.ren, 0, 47, g.winW, 47);

    draw_button({12, 8, 96, 32}, "新增連線", g.page == PAGE_HOME);

    int tx = 116;
    for (int i = 0; i < (int)g.tabs.size(); i++) {
        if (tx + 148 > g.winW - 560) break;
        bool active = (g.page == PAGE_REMOTE && i == g.activeTab);
        draw_button({tx, 8, 120, 32}, g.tabs[i].title, active);
        draw_button({tx + 120, 8, 22, 32}, "x", false);
        tx += 148;
    }

    draw_button({g.winW - 104, 8, 92, 32}, "設定", g.page == PAGE_SETTINGS);

    if (g.page == PAGE_HOME) {
        render_home_page();
    } else if (g.page == PAGE_SETTINGS) {
        render_settings_page();
    } else {
        render_remote_page();
    }

    sdl.RenderPresent(g.ren);
}

int ND_LuiInit(void) {
    if (!load_sdl()) return -10;
    if (sdl.Init(SDL_INIT_VIDEO | SDL_INIT_EVENTS) != 0) { unload_sdl(); return -1; }
    if (sdl.TTFInit() != 0) { sdl.Quit(); unload_sdl(); return -2; }

    g.win = sdl.CreateWindow("NanoDesk Linux", SDL_WINDOWPOS_CENTERED, SDL_WINDOWPOS_CENTERED, 1180, 760, SDL_WINDOW_RESIZABLE | SDL_WINDOW_ALLOW_HIGHDPI);
    if (!g.win) { ND_LuiShutdown(); return -3; }
    g.ren = sdl.CreateRenderer(g.win, -1, SDL_RENDERER_ACCELERATED | SDL_RENDERER_PRESENTVSYNC);
    if (!g.ren) g.ren = sdl.CreateRenderer(g.win, -1, SDL_RENDERER_SOFTWARE);
    if (!g.ren) { ND_LuiShutdown(); return -4; }

    g.font = open_first_font(15);
    g.fontSmall = open_first_font(13);
    g.fontTitle = open_first_font(20);

    char err[256] = {};
    void* probe = ND_LinuxDecCreate(err, sizeof(err));
    if (!probe) { ND_LuiShutdown(); return -5; }
    ND_LinuxDecDestroy(probe);

    sdl.EventState(SDL_DROPFILE, SDL_ENABLE);
    sdl.StartTextInput();
    g.trayActive = ND_TrayStart("nanodesk") != 0;
    render_ui();
    return 0;
}

void ND_LuiShutdown(void) {
    ND_TrayStop();
    std::lock_guard<std::mutex> lk(g.mu);
    if (sdl.StopTextInput) sdl.StopTextInput();
    for (RemoteTab& t : g.tabs) {
        destroy_tab_resources_locked(t);
    }
    g.tabs.clear();
    if (g.font && sdl.TTFCloseFont) { sdl.TTFCloseFont(g.font); g.font = nullptr; }
    if (g.fontSmall && sdl.TTFCloseFont) { sdl.TTFCloseFont(g.fontSmall); g.fontSmall = nullptr; }
    if (g.fontTitle && sdl.TTFCloseFont) { sdl.TTFCloseFont(g.fontTitle); g.fontTitle = nullptr; }
    if (g.ren && sdl.DestroyRenderer) { sdl.DestroyRenderer(g.ren); g.ren = nullptr; }
    if (g.win && sdl.DestroyWindow) { sdl.DestroyWindow(g.win); g.win = nullptr; }
    if (sdl.TTFQuit) sdl.TTFQuit();
    if (sdl.Quit) sdl.Quit();
    unload_sdl();
}

void ND_LuiSetLocalID(const char* id) { std::lock_guard<std::mutex> lk(g.mu); g.localID = id ? id : ""; }
void ND_LuiSetStatus(const char* status) { std::lock_guard<std::mutex> lk(g.mu); g.localStatus = status ? status : ""; }
void ND_LuiSetAutostart(int enabled) { std::lock_guard<std::mutex> lk(g.mu); g.autostart = enabled != 0; }

void ND_LuiInboundBegin(void) { std::lock_guard<std::mutex> lk(g.mu); g.inboundBuilding.clear(); }
void ND_LuiInboundAdd(const char* sid, const char* device, const char* role, int controller) {
    std::lock_guard<std::mutex> lk(g.mu);
    g.inboundBuilding.push_back({sid ? sid : "", device ? device : "", role ? role : "", controller});
}
void ND_LuiInboundEnd(void) { std::lock_guard<std::mutex> lk(g.mu); g.inbound = std::move(g.inboundBuilding); }

void ND_LuiShowApproval(const char* sid, const char* req_id, const char* identity) {
    std::lock_guard<std::mutex> lk(g.mu);
    g.approvals.push_back({sid ? sid : "", req_id ? req_id : "", identity ? identity : ""});
    g.winVisible = true;
    if (g.win && sdl.ShowWindow && sdl.RaiseWindow) {
        sdl.ShowWindow(g.win);
        sdl.RaiseWindow(g.win);
    }
}
void ND_LuiCloseApproval(const char* sid) {
    std::lock_guard<std::mutex> lk(g.mu);
    if (!sid) return;
    g.approvals.erase(std::remove_if(g.approvals.begin(), g.approvals.end(),
        [&](const ApprovalReq& a) { return a.sid == sid; }), g.approvals.end());
}

void ND_LuiHistoryBegin(void) { std::lock_guard<std::mutex> lk(g.mu); g.historyBuilding.clear(); }
void ND_LuiHistoryAdd(const char* server, const char* id, const char* password, int has_wallpaper) {
    std::lock_guard<std::mutex> lk(g.mu);
    g.historyBuilding.push_back({server ? server : "", id ? id : "", password ? password : "", has_wallpaper != 0});
}
void ND_LuiHistoryEnd(void) { std::lock_guard<std::mutex> lk(g.mu); g.history = std::move(g.historyBuilding); }

void ND_LuiOpenTab(const char* sid, const char* title) {
    std::lock_guard<std::mutex> lk(g.mu);
    if (!sid) return;
    int idx = find_tab_locked(sid);
    if (idx < 0) {
        RemoteTab t;
        t.sid = sid;
        t.title = title ? title : sid;
        char err[256] = {};
        t.dec = ND_LinuxDecCreate(err, sizeof(err));
        g.tabs.push_back(t);
        idx = (int)g.tabs.size() - 1;
    }
    g.activeTab = idx;
    g.page = PAGE_REMOTE;
}

void ND_LuiSetTabStatus(const char* sid, const char* status) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0) g.tabs[idx].status = status ? status : "";
}
void ND_LuiSetTabFileStatus(const char* sid, const char* status) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0) g.tabs[idx].fileStatus = status ? status : "";
}
void ND_LuiSetTabControl(const char* sid, int is_controller, int local_active) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0) {
        g.tabs[idx].isController = is_controller != 0;
        g.tabs[idx].localActive = local_active != 0;
    }
}
void ND_LuiSetTabMonitors(const char* sid, int current, int count) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0) {
        g.tabs[idx].curMon = current;
        g.tabs[idx].monCount = std::max(1, count);
    }
}
void ND_LuiSetTabClipboard(const char* sid, int enabled) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0) g.tabs[idx].clipOn = enabled != 0;
}
void ND_LuiCloseTab(const char* sid) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx < 0) return;
    destroy_tab_resources_locked(g.tabs[idx]);
    g.tabs.erase(g.tabs.begin() + idx);
    if (g.tabs.empty()) {
        g.activeTab = -1;
        if (g.page == PAGE_REMOTE) g.page = PAGE_HOME;
    } else if (g.activeTab >= (int)g.tabs.size()) {
        g.activeTab = (int)g.tabs.size() - 1;
    }
}

void ND_LuiChatAdd(const char* sid, const char* text, int local) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0 && text) {
        g.tabs[idx].chatLines.push_back({text, local != 0});
        if (g.tabs[idx].chatLines.size() > 50) g.tabs[idx].chatLines.erase(g.tabs[idx].chatLines.begin());
        if (!local) g.tabs[idx].chatOpen = true;
    }
}
void ND_LuiSetLaser(const char* sid, const char* id, const char* name, const char* color, double x, double y) {
    (void)id; (void)color;
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0) {
        g.tabs[idx].hasLaser = (x >= 0 && y >= 0);
        g.tabs[idx].laserName = name ? name : "";
        g.tabs[idx].laserX = x;
        g.tabs[idx].laserY = y;
    }
}
void ND_LuiSetMCP(const char* sid, const char* mode_label, const char* detail, int enabled, int pending_grant, int busy) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0) {
        g.tabs[idx].mcpLabel = mode_label ? mode_label : "AI";
        g.tabs[idx].mcpDetail = detail ? detail : "";
        g.tabs[idx].mcpEnabled = enabled;
        g.tabs[idx].mcpPendingGrant = pending_grant;
        g.tabs[idx].mcpBusy = busy;
        if (pending_grant) g.tabs[idx].mcpOpen = true;
    }
}
void ND_LuiSetMCPJobs(const char* sid, const char* summary) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx >= 0) g.tabs[idx].mcpJobs = summary ? summary : "";
}
void ND_LuiShowQR(const char* matrix, int size, const char* summary) {
    std::lock_guard<std::mutex> lk(g.mu);
    g.qrMatrix = matrix ? matrix : "";
    g.qrSize = size;
    g.qrSummary = summary ? summary : "";
    g.qrOpen = (size > 0 && !g.qrMatrix.empty());
    g.page = PAGE_SETTINGS;
}

int ND_LuiRenderFrame(const char* sid, const uint8_t* annexb, int len) {
    std::lock_guard<std::mutex> lk(g.mu);
    int idx = find_tab_locked(sid);
    if (idx < 0 || !annexb || len <= 0) return -1;
    RemoteTab& t = g.tabs[idx];
    if (!t.dec) return -1;

    NDDecodedI420 decOut{};
    int rc = ND_LinuxDecDecode(t.dec, annexb, len, &decOut);
    if (rc <= 0) return rc;

    int w = decOut.width, h = decOut.height;
    int uvW = w / 2, uvH = h / 2;
    if (w <= 0 || h <= 0 || uvW <= 0 || uvH <= 0 || decOut.y_stride < w || decOut.uv_stride < uvW || !decOut.y || !decOut.u || !decOut.v) {
        return -2;
    }
    t.pendingY.resize((size_t)w * (size_t)h);
    t.pendingU.resize((size_t)uvW * (size_t)uvH);
    t.pendingV.resize((size_t)uvW * (size_t)uvH);
    for (int r = 0; r < h; r++) memcpy(t.pendingY.data() + (size_t)r * (size_t)w, decOut.y + (size_t)r * (size_t)decOut.y_stride, (size_t)w);
    for (int r = 0; r < uvH; r++) {
        memcpy(t.pendingU.data() + (size_t)r * (size_t)uvW, decOut.u + (size_t)r * (size_t)decOut.uv_stride, (size_t)uvW);
        memcpy(t.pendingV.data() + (size_t)r * (size_t)uvW, decOut.v + (size_t)r * (size_t)decOut.uv_stride, (size_t)uvW);
    }
    t.pendingW = w;
    t.pendingH = h;
    t.pendingDirty = true;
    return 1;
}

int ND_LuiPoll(NDLuiEvent* out) {
    int showReq = 0, quitReq = 0;
    ND_TrayPoll(&showReq, &quitReq);
    if (quitReq) {
        memset(out, 0, sizeof(*out));
        out->kind = 1;
        return 1;
    }
    if (showReq) {
        std::lock_guard<std::mutex> lk(g.mu);
        g.winVisible = true;
        if (g.win && sdl.ShowWindow && sdl.RaiseWindow) {
            sdl.ShowWindow(g.win);
            sdl.RaiseWindow(g.win);
        }
    }
    if (g.winVisible) render_ui();

    SDL_Event ev;
    if (!sdl.WaitEventTimeout(&ev, g.winVisible ? 16 : 50)) return 0;

    memset(out, 0, sizeof(*out));
    std::lock_guard<std::mutex> lk(g.mu);

    if (ev.type == SDL_QUIT || (ev.type == SDL_WINDOWEVENT && ev.window.event == SDL_WINDOWEVENT_CLOSE)) {
        if (g.trayActive) {
            g.winVisible = false;
            if (g.win && sdl.HideWindow) sdl.HideWindow(g.win);
            return 0;
        }
        out->kind = 1;
        return 1;
    }
    if (ev.type == SDL_DROPFILE) {
        if (ev.drop.file) {
            if (g.page == PAGE_REMOTE && g.activeTab >= 0 && g.activeTab < (int)g.tabs.size()) {
                snprintf(out->session, sizeof(out->session), "%s", g.tabs[g.activeTab].sid.c_str());
                out->kind = 19;
                snprintf(out->text, sizeof(out->text), "%s", ev.drop.file);
                sdl.free(ev.drop.file);
                return 1;
            }
            sdl.free(ev.drop.file);
        }
        return 0;
    }
    if (ev.type == SDL_MOUSEBUTTONDOWN || ev.type == SDL_MOUSEBUTTONUP) {
        int mx = ev.button.x, my = ev.button.y;
        bool down = ev.type == SDL_MOUSEBUTTONDOWN;
        if (down && my < 48) {
            if (pt_in(mx, my, {12, 8, 96, 32})) { g.page = PAGE_HOME; return 0; }
            int tx = 116;
            for (int i = 0; i < (int)g.tabs.size(); i++) {
                if (tx + 148 > g.winW - 560) break;
                if (pt_in(mx, my, {tx, 8, 120, 32})) { g.activeTab = i; g.page = PAGE_REMOTE; return 0; }
                if (pt_in(mx, my, {tx + 120, 8, 22, 32})) {
                    snprintf(out->session, sizeof(out->session), "%s", g.tabs[i].sid.c_str());
                    out->kind = 3;
                    return 1;
                }
                tx += 148;
            }
            if (pt_in(mx, my, {g.winW - 104, 8, 92, 32})) { g.page = PAGE_SETTINGS; return 0; }
            if (g.page == PAGE_REMOTE) return handle_remote_toolbar_click(mx, my, out);
            return 0;
        }
        if (down && g.page == PAGE_HOME) return handle_home_click(mx, my, out);
        if (down && g.page == PAGE_SETTINGS) return handle_settings_click(mx, my, out);
        if (g.page == PAGE_REMOTE && my >= 48) return handle_remote_canvas_mouse(ev, out);
        return 0;
    }
    if (ev.type == SDL_MOUSEWHEEL && g.page == PAGE_SETTINGS) {
        g.settingsScroll = std::max(0, std::min(360, g.settingsScroll - ev.wheel.y * 36));
        return 0;
    }
    if ((ev.type == SDL_MOUSEMOTION || ev.type == SDL_MOUSEWHEEL) && g.page == PAGE_REMOTE) {
        return handle_remote_canvas_mouse(ev, out);
    }
    if (ev.type == SDL_TEXTINPUT) {
        if (g.page == PAGE_HOME || g.page == PAGE_SETTINGS || (g.page == PAGE_REMOTE && g.focusField == 11)) {
            if (std::string* dst = focused_string_locked()) {
                if (dst->size() < 480) *dst += ev.text.text;
            }
            return 0;
        }
        if (g.page == PAGE_REMOTE) return handle_remote_key(ev, out);
    }
    if (ev.type == SDL_KEYDOWN || ev.type == SDL_KEYUP) {
        bool down = ev.type == SDL_KEYDOWN;
        if (g.page == PAGE_HOME || g.page == PAGE_SETTINGS || (g.page == PAGE_REMOTE && g.focusField == 11)) {
            if (down && ev.key.keysym.scancode == SDL_SCANCODE_BACKSPACE) {
                if (std::string* dst = focused_string_locked()) {
                    if (!dst->empty()) dst->pop_back();
                }
            } else if (down && ev.key.keysym.scancode == SDL_SCANCODE_RETURN) {
                if (g.page == PAGE_HOME) {
                    out->kind = 2;
                    snprintf(out->text, sizeof(out->text), "%s|%s", g.targetID.c_str(), g.connPass.c_str());
                    return 1;
                }
                if (g.page == PAGE_REMOTE && g.focusField == 11 && g.activeTab >= 0 && g.activeTab < (int)g.tabs.size()) {
                    RemoteTab& t = g.tabs[g.activeTab];
                    if (!t.chatInput.empty()) {
                        snprintf(out->session, sizeof(out->session), "%s", t.sid.c_str());
                        out->kind = 22;
                        snprintf(out->text, sizeof(out->text), "%s", t.chatInput.c_str());
                        t.chatInput.clear();
                        return 1;
                    }
                }
            }
            return 0;
        }
        if (g.page == PAGE_REMOTE) return handle_remote_key(ev, out);
    }
    return 0;
}
