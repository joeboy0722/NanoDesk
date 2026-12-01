// Included only by ui.cpp; all tray/UI state belongs to the native UI thread.
static constexpr UINT trayCallback = WM_APP + 91;
static constexpr UINT trayIconID = 1, trayOpenCommand = 0x5100, trayExitCommand = 0x5110;
static constexpr UINT_PTR trayRetryTimer = 0x4e44;
static UINT taskbarCreated = 0;
static bool trayAdded = false, trayVersion4 = false, trayHidden = false, quitAfterSave = false;
static bool trayHidePending = false, trayFallbackMinimized = false, trayNoticeShown = false;
static std::wstring trayPreviousStatus;
static constexpr auto trayUnavailableMessage = L"系統匣尚未就緒，按 X 將暫時縮小至工作列；可從視窗選單選擇「離開 NanoDesk」。";
static std::vector<HWND> trayHiddenWindows;
static HWND trayLastFocus = nullptr;
using TrayNotify = BOOL(WINAPI *)(DWORD, PNOTIFYICONDATAW);
static TrayNotify trayNotify = Shell_NotifyIconW;
static unsigned trayAdds = 0, trayDeletes = 0;

static void clearTrayNotice() {
    if(!trayNoticeShown) return;
    wchar_t text[512]={};GetWindowTextW(statusText,text,ARRAYSIZE(text));
    if(wcscmp(text,trayUnavailableMessage)==0) SetWindowTextW(statusText,trayPreviousStatus.c_str());
    trayNoticeShown=false;trayPreviousStatus.clear();
}

static NOTIFYICONDATAW trayData() {
    NOTIFYICONDATAW data = {};
    data.cbSize = sizeof(data); data.hWnd = mainWindow; data.uID = trayIconID;
    data.uFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP;
    data.uCallbackMessage = trayCallback;
    data.hIcon = LoadIconW(instance, MAKEINTRESOURCEW(1));
    if (!data.hIcon) data.hIcon = LoadIconW(nullptr, IDI_APPLICATION);
    std::wstring tooltip = L"NanoDesk APP";
    if (!localID.empty()) tooltip += L" · " + localID;
    tooltip += L"\n雙擊開啟，右鍵選單可離開";
    wcsncpy(data.szTip, tooltip.c_str(), ARRAYSIZE(data.szTip)-1);
    return data;
}
static bool addTrayIcon() {
    if (trayAdded) return true;
    auto data = trayData(); ++trayAdds;
    // A shell timeout/recreation can leave an icon present even though our
    // previous add was reported unsuccessful. Recover it instead of looping.
    if (!trayNotify(NIM_ADD, &data) && !trayNotify(NIM_MODIFY, &data)) {
        SetTimer(mainWindow, trayRetryTimer, 2000, nullptr);
        return false;
    }
    trayAdded = true; data.uVersion = NOTIFYICON_VERSION_4;
    trayVersion4 = trayNotify(NIM_SETVERSION, &data) != FALSE;
    KillTimer(mainWindow, trayRetryTimer);
    clearTrayNotice();
    return true;
}
static void removeTrayIcon() {
    KillTimer(mainWindow, trayRetryTimer);
    if (trayAdded) {
        auto data = trayData(); ++trayDeletes; trayNotify(NIM_DELETE, &data);
    }
    trayAdded = trayVersion4 = false;
}
static void updateTrayTip() {
    if (!trayAdded) return;
    auto data = trayData(); data.uFlags = NIF_TIP | NIF_SHOWTIP;
    trayNotify(NIM_MODIFY, &data);
}
static BOOL CALLBACK collectTrayWindows(HWND h, LPARAM) {
    if (h == mainWindow || !IsWindowVisible(h)) return TRUE;
    wchar_t cls[64] = {}; GetClassNameW(h, cls, ARRAYSIZE(cls));
    if (wcsncmp(cls, L"ND", 2) == 0) trayHiddenWindows.push_back(h);
    return TRUE;
}
static void openFromTray(bool activate = true) {
    if (!mainWindow || !IsWindow(mainWindow)) return;
    // Clear intent before ShowWindow sends synchronous restore/size messages.
    trayHidePending = trayFallbackMinimized = false;
    ShowWindow(mainWindow, activate ? (IsIconic(mainWindow) ? SW_RESTORE : SW_SHOW) : SW_SHOWNA);
    for (HWND h : trayHiddenWindows) {
        DWORD process = 0; GetWindowThreadProcessId(h, &process);
        if (IsWindow(h) && process == GetCurrentProcessId()) ShowWindow(h, SW_SHOWNA);
    }
    trayHiddenWindows.clear(); trayHidden = false;
    if (activate) {
        SetForegroundWindow(mainWindow);
        if (trayLastFocus && IsWindowVisible(trayLastFocus) && IsChild(mainWindow, trayLastFocus))
            SetFocus(trayLastFocus);
    }
    trayLastFocus = nullptr;
    syncInput();
}
static void hideToTray() {
    trayHidePending = true;
    if (!trayHidden) {
        trayLastFocus = GetFocus(); trayHiddenWindows.clear();
        EnumThreadWindows(GetCurrentThreadId(), collectTrayWindows, 0);
        ReleaseCapture();
        for (HWND h : trayHiddenWindows) ShowWindow(h, SW_HIDE);
        trayHidden = true;
    }
    if(addTrayIcon()) {
        trayHidePending = trayFallbackMinimized = false;
        ShowWindow(mainWindow,SW_HIDE);
    } else {
        if(!trayNoticeShown) {
            wchar_t text[512]={};GetWindowTextW(statusText,text,ARRAYSIZE(text));
            trayPreviousStatus=text;trayNoticeShown=true;
        }
        SetWindowTextW(statusText,trayUnavailableMessage);
        trayFallbackMinimized=true;
        // Retain a reachable taskbar button while Explorer is unavailable.
        ShowWindow(mainWindow,SW_SHOWMINNOACTIVE);
    }
    syncInput();
}
static void retryTrayIcon() {
    if(addTrayIcon() && trayHidePending) hideToTray();
}
static HMENU makeTrayMenu() {
    HMENU menu = CreatePopupMenu();
    AppendMenuW(menu, MF_STRING, trayOpenCommand, L"開啟");
    AppendMenuW(menu, MF_SEPARATOR, 0, nullptr);
    AppendMenuW(menu, MF_STRING | (quitAfterSave ? MF_GRAYED : 0), trayExitCommand, L"離開");
    SetMenuDefaultItem(menu, trayOpenCommand, FALSE);
    return menu;
}
static void requestAppExit() {
    if (quitAfterSave) return;
    bool connected = inboundCount > 0 || !approvals.empty() ||
        std::any_of(remotes.begin(), remotes.end(), [](const auto &entry) {
            return entry.second->hwnd && !entry.second->ended;
        });
    if (connected || dirty) openFromTray();
    if (connected && MessageBoxW(mainWindow, L"離開 NanoDesk 會中斷所有連線。確定離開？", L"離開 NanoDesk",
                                 MB_YESNO | MB_DEFBUTTON2 | MB_ICONWARNING) != IDYES) return;
    if (dirty) {
        int choice = MessageBoxW(mainWindow, L"設定尚未儲存。是否儲存後離開？\n選擇「否」會捨棄變更。",
                                 L"離開 NanoDesk", MB_YESNOCANCEL | MB_ICONQUESTION);
        if (choice == IDCANCEL) return;
        if (choice == IDYES) { quitAfterSave = true; save(false); return; }
    }
    DestroyWindow(mainWindow);
}
static void trayEvent(WPARAM w, LPARAM l) {
    UINT event = trayVersion4 ? LOWORD(l) : UINT(l);
    UINT iconID = trayVersion4 ? HIWORD(l) : UINT(w);
    if (iconID != trayIconID) return;
    if (event == WM_LBUTTONDBLCLK || event == NIN_KEYSELECT) {
        openFromTray();
    } else if (event == WM_CONTEXTMENU || (!trayVersion4 && event == WM_RBUTTONUP)) {
        POINT at = {GET_X_LPARAM(w), GET_Y_LPARAM(w)};
        if (!trayVersion4 || (at.x == -1 && at.y == -1)) GetCursorPos(&at);
        HMENU menu = makeTrayMenu(); SetForegroundWindow(mainWindow);
        UINT choice = TrackPopupMenu(menu, TPM_RETURNCMD | TPM_RIGHTBUTTON, at.x, at.y, 0, mainWindow, nullptr);
        DestroyMenu(menu); PostMessageW(mainWindow, WM_NULL, 0, 0);
        if (choice == trayOpenCommand) openFromTray();
        else if (choice == trayExitCommand) requestAppExit();
    }
}
static void initTray() {
    taskbarCreated = RegisterWindowMessageW(L"TaskbarCreated");
    // Explorer runs at medium integrity; permit only shell lifecycle/callback
    // messages to this elevated window, without permitting WM_COMMAND injection.
    if (taskbarCreated) ChangeWindowMessageFilterEx(mainWindow, taskbarCreated, MSGFLT_ALLOW, nullptr);
    ChangeWindowMessageFilterEx(mainWindow, trayCallback, MSGFLT_ALLOW, nullptr);
    HMENU system = GetSystemMenu(mainWindow, FALSE);
    AppendMenuW(system, MF_SEPARATOR, 0, nullptr);
    AppendMenuW(system, MF_STRING, trayExitCommand, L"離開 NanoDesk");
    addTrayIcon();
}

// Regression tests substitute the shell result while driving real window
// messages, visibility, settings-save and shutdown paths.
static BOOL WINAPI successfulTrayNotify(DWORD, PNOTIFYICONDATAW) { return TRUE; }
static BOOL WINAPI failedTrayNotify(DWORD, PNOTIFYICONDATAW) { return FALSE; }
static BOOL WINAPI duplicateTrayNotify(DWORD operation,PNOTIFYICONDATAW) {return operation!=NIM_ADD;}
extern "C" int ND_TestTray(int op) {
    if(op==9) trayNotify=successfulTrayNotify;
    if(op==10) trayNotify=failedTrayNotify;
    if(op==11) {removeTrayIcon();trayNotify=duplicateTrayNotify;addTrayIcon();}
    if (op >= 0 && op <= 2) {
        removeTrayIcon();
        trayNotify = op == 1 ? successfulTrayNotify : op == 2 ? failedTrayNotify : Shell_NotifyIconW;
        if (IsWindow(mainWindow)) addTrayIcon();
    }
    if (op == 4) return int(trayAdds);
    if (op == 5) return int(trayDeletes);
    if (op == 7) return int(taskbarCreated);
    if (op == 8) {
        HMENU menu = makeTrayMenu(); wchar_t a[16] = {}, b[16] = {};
        GetMenuStringW(menu, trayOpenCommand, a, ARRAYSIZE(a), MF_BYCOMMAND);
        GetMenuStringW(menu, trayExitCommand, b, ARRAYSIZE(b), MF_BYCOMMAND);
        bool valid = wcscmp(a,L"開啟") == 0 && wcscmp(b,L"離開") == 0 &&
                     GetMenuDefaultItem(menu,FALSE,0) == trayOpenCommand;
        DestroyMenu(menu); return valid;
    }
    return (trayAdded ? 1 : 0) | (trayHidden ? 2 : 0) | (trayVersion4 ? 4 : 0) |
           (IsWindow(mainWindow) ? 8 : 0) | (running ? 16 : 0) | (quitAfterSave ? 32 : 0) |
           (trayFallbackMinimized ? 64 : 0) | (trayHidePending ? 128 : 0);
}
