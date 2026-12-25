#ifndef NANODESK_LINUX_GUI_STATE_H
#define NANODESK_LINUX_GUI_STATE_H

#include "ui.h"
#include "decoder.h"
#include "tray_linux.h"
#include <SDL2/SDL.h>
#include <SDL2/SDL_ttf.h>
#include <mutex>
#include <string>
#include <vector>

constexpr SDL_Color COL_PAPER  = {255, 255, 255, 255};
constexpr SDL_Color COL_SHELL  = {245, 244, 241, 255};
constexpr SDL_Color COL_INK    = {32, 38, 46, 255};
constexpr SDL_Color COL_BLUE   = {36, 88, 211, 255};
constexpr SDL_Color COL_RED    = {200, 48, 48, 255};
constexpr SDL_Color COL_GREEN  = {16, 150, 90, 255};
constexpr SDL_Color COL_AMBER  = {217, 119, 6, 255};
constexpr SDL_Color COL_MUTED  = {87, 97, 111, 255};
constexpr SDL_Color COL_EDGE   = {217, 220, 225, 255};
constexpr SDL_Color COL_CANVAS = {22, 26, 32, 255};
constexpr SDL_Color COL_WHITE  = {255, 255, 255, 255};

enum PageMode { PAGE_HOME = 0, PAGE_SETTINGS = 1, PAGE_REMOTE = 2 };

struct SDLAPI {
    void* libSDL = nullptr;
    void* libTTF = nullptr;

    int (*Init)(Uint32) = nullptr;
    void (*Quit)(void) = nullptr;
    SDL_Window* (*CreateWindow)(const char*, int, int, int, int, Uint32) = nullptr;
    void (*DestroyWindow)(SDL_Window*) = nullptr;
    void (*ShowWindow)(SDL_Window*) = nullptr;
    void (*HideWindow)(SDL_Window*) = nullptr;
    void (*RaiseWindow)(SDL_Window*) = nullptr;
    void (*GetWindowSize)(SDL_Window*, int*, int*) = nullptr;
    int (*SetWindowFullscreen)(SDL_Window*, Uint32) = nullptr;
    SDL_Renderer* (*CreateRenderer)(SDL_Window*, int, Uint32) = nullptr;
    void (*DestroyRenderer)(SDL_Renderer*) = nullptr;
    int (*SetRenderDrawColor)(SDL_Renderer*, Uint8, Uint8, Uint8, Uint8) = nullptr;
    int (*RenderFillRect)(SDL_Renderer*, const SDL_Rect*) = nullptr;
    int (*RenderDrawRect)(SDL_Renderer*, const SDL_Rect*) = nullptr;
    int (*RenderDrawLine)(SDL_Renderer*, int, int, int, int) = nullptr;
    int (*RenderCopy)(SDL_Renderer*, SDL_Texture*, const SDL_Rect*, const SDL_Rect*) = nullptr;
    void (*RenderPresent)(SDL_Renderer*) = nullptr;
    SDL_Texture* (*CreateTexture)(SDL_Renderer*, Uint32, int, int, int) = nullptr;
    SDL_Texture* (*CreateTextureFromSurface)(SDL_Renderer*, SDL_Surface*) = nullptr;
    void (*DestroyTexture)(SDL_Texture*) = nullptr;
    int (*UpdateYUVTexture)(SDL_Texture*, const SDL_Rect*, const Uint8*, int, const Uint8*, int, const Uint8*, int) = nullptr;
    void (*FreeSurface)(SDL_Surface*) = nullptr;
    void (*StartTextInput)(void) = nullptr;
    void (*StopTextInput)(void) = nullptr;
    int (*WaitEventTimeout)(SDL_Event*, int) = nullptr;
    void (*EventState)(Uint32, int) = nullptr;
    void (*free)(void*) = nullptr;

    int (*TTFInit)(void) = nullptr;
    void (*TTFQuit)(void) = nullptr;
    TTF_Font* (*TTFOpenFont)(const char*, int) = nullptr;
    void (*TTFCloseFont)(TTF_Font*) = nullptr;
    int (*TTFSizeUTF8)(TTF_Font*, const char*, int*, int*) = nullptr;
    SDL_Surface* (*TTFRenderUTF8Blended)(TTF_Font*, const char*, SDL_Color) = nullptr;
};

struct InboundItem {
    std::string sid;
    std::string device;
    std::string role;
    int controller = 0;
};

struct HistoryItem {
    std::string server;
    std::string id;
    std::string password;
    bool hasWallpaper = false;
};

struct ApprovalReq {
    std::string sid;
    std::string reqID;
    std::string identity;
};

struct ChatLine {
    std::string text;
    bool local = false;
};

struct RemoteTab {
    std::string sid;
    std::string title;
    std::string status;
    std::string fileStatus;
    void* dec = nullptr;
    SDL_Texture* tex = nullptr;
    int texW = 0, texH = 0;
    std::vector<uint8_t> pendingY, pendingU, pendingV;
    int pendingW = 0, pendingH = 0;
    bool pendingDirty = false;
    bool audioOn = false;
    bool clipOn = true;
    bool laserOn = false;
    bool chatOpen = false;
    bool mcpOpen = false;
    bool isController = true;
    bool localActive = false;
    int curMon = 0;
    int monCount = 1;

    // Laser overlay
    bool hasLaser = false;
    std::string laserName;
    double laserX = 0, laserY = 0;

    // Chat
    std::vector<ChatLine> chatLines;
    std::string chatInput;

    // MCP
    std::string mcpLabel = "AI:關閉";
    std::string mcpDetail;
    std::string mcpJobs;
    int mcpEnabled = 0;
    int mcpPendingGrant = 0;
    int mcpBusy = 0;
};

struct UIState {
    SDL_Window* win = nullptr;
    SDL_Renderer* ren = nullptr;
    TTF_Font* font = nullptr;
    TTF_Font* fontSmall = nullptr;
    TTF_Font* fontTitle = nullptr;

    std::mutex mu;
    PageMode page = PAGE_HOME;
    int winW = 1180, winH = 760;
    bool fullscreen = false;
    bool trayActive = false;
    bool winVisible = true;
    bool autostart = false;

    std::string localID = "連線中...";
    std::string localStatus = "正在連線伺服器...";
    std::vector<RemoteTab> tabs;
    int activeTab = -1;

    // Home lists & approval
    std::vector<InboundItem> inbound, inboundBuilding;
    std::vector<HistoryItem> history, historyBuilding;
    std::vector<ApprovalReq> approvals;

    // Focus fields:
    // Home: 0=targetID, 1=connPass
    // Settings: 2=server, 3=ca, 4=viewPwd, 5=stdPwd, 6=adminPwd, 7=uploadGiB, 8=globalPort, 9=sessionPort, 10=profilePath
    // Remote: 11=chatInput
    int focusField = 0;
    std::string targetID;
    std::string connPass;

    // Settings fields
    std::string cfgServer;
    std::string cfgCA;
    std::string cfgViewPwd;
    std::string cfgStdPwd;
    std::string cfgAdminPwd;
    std::string cfgUploadGiB = "1";
    std::string cfgGlobalPort = "27910";
    std::string cfgSessionPort = "27911";
    std::string cfgProfilePath = "/tmp/nanodesk.ndprofile";
    bool cfgUnattended = false;
    bool cfgClipboard = true;
    bool cfgRelayOnly = false;
    bool cfgRelayTLSOnly = false;
    bool cfgFullRemoteAuth = false;
    bool cfgAutoResumeHB = false;
    bool cfgShareKey = false;
    int settingsScroll = 0;

    // QR overlay
    bool qrOpen = false;
    std::string qrMatrix;
    int qrSize = 0;
    std::string qrSummary;

    SDL_Rect canvasDst = {0, 48, 1180, 712};
};

extern SDLAPI sdl;
extern UIState g;

// Shared drawing helpers (ui_core.cpp)
void fill_rect(SDL_Rect r, SDL_Color c);
void draw_rect(SDL_Rect r, SDL_Color c);
void draw_text(TTF_Font* f, const std::string& s, int x, int y, SDL_Color c);
void draw_button(SDL_Rect r, const std::string& label, bool primary, SDL_Color bgOverride = {0,0,0,0});
void draw_input(SDL_Rect r, const std::string& val, const std::string& placeholder, bool focused, bool mask);
void draw_checkbox(SDL_Rect r, const std::string& label, bool checked);
bool pt_in(int x, int y, SDL_Rect r);
std::string* focused_string_locked();

// Page render & event handlers
void render_home_page();
int handle_home_click(int mx, int my, NDLuiEvent* out);

void render_settings_page();
int handle_settings_click(int mx, int my, NDLuiEvent* out);

void render_remote_page();
int handle_remote_toolbar_click(int mx, int my, NDLuiEvent* out);
int handle_remote_canvas_mouse(const SDL_Event& ev, NDLuiEvent* out);
int handle_remote_key(const SDL_Event& ev, NDLuiEvent* out);

#endif
