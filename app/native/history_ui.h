// Included only in ui.cpp to share the native theme and event queue.
struct HistoryCard {
    std::string server, id;
    std::wstring name, password;
    std::vector<unsigned char> pixels;
    int width = 0, height = 0;
    bool allowAI = false;
};
static std::vector<HistoryCard> historyCards, pendingHistory;
static int historyScroll = 0, historySelected = -1;
static HWND historyEditor = nullptr, historyNameEdit, historyPasswordEdit, historyAllowAICheck;
static std::string historyEditID, historyEditServer;

static int historyColumns(int width) { return std::max(1, width / S(240)); }
static RECT historyCardRect(int index, int width) {
    int columns = historyColumns(width), gap = S(14);
    int cardWidth = (width - (columns-1)*gap) / columns;
    int x = (index % columns) * (cardWidth + gap);
    int y = (index / columns) * S(146) - historyScroll;
    return {x, y, x+cardWidth, y+S(132)};
}
static void historyScrollTo(int position) {
    RECT rc; GetClientRect(historyPane, &rc);
    int rows = (int(historyCards.size())+historyColumns(rc.right)-1)/historyColumns(rc.right);
    int total = rows ? rows*S(146)-S(14) : 0;
    historyScroll = std::clamp(position, 0, std::max(0, total-int(rc.bottom)));
    SCROLLINFO info = {sizeof(info), SIF_RANGE | SIF_PAGE | SIF_POS};
    info.nMin = 0; info.nMax = std::max(0,total-1); info.nPage = std::max(1L,rc.bottom); info.nPos = historyScroll;
    SetScrollInfo(historyPane, SB_VERT, &info, TRUE);
    InvalidateRect(historyPane, nullptr, FALSE);
}
static int historyHit(POINT point) {
    RECT rc; GetClientRect(historyPane,&rc);
    for (int i=0;i<int(historyCards.size());++i) {
        RECT card=historyCardRect(i,rc.right);
        if (PtInRect(&card,point)) return i;
    }
    return -1;
}
static void historyConnect(int index) {
    if (index>=0 && index<int(historyCards.size())) push(44,"",historyCards[index].id);
}
static LRESULT CALLBACK historyEditProc(HWND h, UINT msg, WPARAM w, LPARAM l) {
    if (LRESULT themed=themeMessage(h,msg,w,l)) return themed;
    switch(msg) {
    case WM_COMMAND:
        if (LOWORD(w)==IDOK) {
            bool allowAI = SendMessageW(historyAllowAICheck, BM_GETCHECK, 0, 0) == BST_CHECKED;
            push(43,"","{\"server\":"+escape(wide(historyEditServer.c_str()))+",\"id\":"+escape(wide(historyEditID.c_str()))+",\"name\":"+escape(text(historyNameEdit))+
                          ",\"password\":"+escape(text(historyPasswordEdit))+",\"allow_ai\":"+std::string(allowAI?"true":"false")+"}");
            DestroyWindow(h);
        } else if (LOWORD(w)==IDCANCEL) DestroyWindow(h);
        return 0;
    case WM_CLOSE: DestroyWindow(h); return 0;
    case WM_DESTROY: historyEditor=nullptr; historyEditID.clear(); return 0;
    }
    return DefWindowProcW(h,msg,w,l);
}
static void historyEdit(int index) {
    if (index<0 || index>=int(historyCards.size())) return;
    if (historyEditor) { SetForegroundWindow(historyEditor); return; }
    const auto &card=historyCards[index];
    historyEditID=card.id;
    historyEditServer=card.server;
    RECT owner; GetWindowRect(mainWindow,&owner);
    historyEditor=CreateWindowExW(WS_EX_CONTROLPARENT,L"NDHistoryEdit",L"編輯電腦 · 名稱與密碼",
                      WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU,owner.left+S(100),owner.top+S(100),S(440),S(340),
                      mainWindow,nullptr,instance,nullptr);
    label(historyEditor,(L"電腦 ID　"+wide(card.id.c_str())).c_str(),24,18,380,24);
    label(historyEditor,L"名稱",24,54,370,22);
    historyNameEdit=control(historyEditor,L"EDIT",card.name.c_str(),WS_BORDER | ES_AUTOHSCROLL | WS_TABSTOP,701,24,80,370,30);
    SendMessageW(historyNameEdit,EM_SETLIMITTEXT,80,0);
    label(historyEditor,L"連線密碼（留空即不儲存密碼）",24,122,370,22);
    historyPasswordEdit=control(historyEditor,L"EDIT",card.password.c_str(),WS_BORDER | ES_AUTOHSCROLL | ES_PASSWORD | WS_TABSTOP,702,24,148,370,30);
    SendMessageW(historyPasswordEdit,EM_SETLIMITTEXT,64,0);
    historyAllowAICheck=control(historyEditor,L"BUTTON",L"允許 AI 主動連線（完全遠端授權）",BS_AUTOCHECKBOX | WS_TABSTOP,703,24,190,370,28);
    SendMessageW(historyAllowAICheck,BM_SETCHECK,card.allowAI?BST_CHECKED:BST_UNCHECKED,0);
    control(historyEditor,L"BUTTON",L"取消",WS_TABSTOP,IDCANCEL,184,244,100,34);
    control(historyEditor,L"BUTTON",L"儲存",WS_TABSTOP | BS_DEFPUSHBUTTON,IDOK,294,244,100,34);
    ShowWindow(historyEditor,SW_SHOW); SetFocus(historyNameEdit);
}
static void historyMenu(int index, POINT at) {
    if (index<0 || index>=int(historyCards.size())) return;
    historySelected=index; InvalidateRect(historyPane,nullptr,FALSE);
    HMENU menu=CreatePopupMenu();
    AppendMenuW(menu,MF_STRING,1,L"連線");
    AppendMenuW(menu,MF_STRING,2,L"編輯名稱與密碼…");
    AppendMenuW(menu,MF_SEPARATOR,0,nullptr);
    AppendMenuW(menu,MF_STRING,3,L"移除紀錄");
    int choice=TrackPopupMenu(menu,TPM_RETURNCMD | TPM_RIGHTBUTTON,at.x,at.y,0,historyPane,nullptr);
    DestroyMenu(menu);
    if (choice==1) historyConnect(index);
    else if (choice==2) historyEdit(index);
    else if (choice==3) push(45,"",historyCards[index].id);
}
static LRESULT CALLBACK historyProc(HWND h, UINT msg, WPARAM w, LPARAM l) {
    switch(msg) {
    case WM_ERASEBKGND: return TRUE;
    case WM_SIZE: if (historyPane) historyScrollTo(historyScroll); return 0;
    case WM_PAINT: {
        PAINTSTRUCT ps; HDC target=BeginPaint(h,&ps);
        RECT rc; GetClientRect(h,&rc);
        HDC dc=CreateCompatibleDC(target);
        HBITMAP bitmap=CreateCompatibleBitmap(target,std::max(1L,rc.right),std::max(1L,rc.bottom));
        HGDIOBJ previous=SelectObject(dc,bitmap);
        fill(dc,rc,highContrast?GetSysColor(COLOR_WINDOW):paper);
        SetBkMode(dc,TRANSPARENT);
        if (historyCards.empty()) {
            SetTextColor(dc,highContrast?GetSysColor(COLOR_WINDOWTEXT):muted);
            SelectObject(dc,smallFont);
            RECT empty={S(4),S(16),rc.right-S(4),rc.bottom};
            DrawTextW(dc,L"成功連線的電腦會顯示在這裡。",-1,&empty,DT_LEFT | DT_WORDBREAK);
        }
        for (int i=0;i<int(historyCards.size());++i) {
            const auto &c=historyCards[i]; RECT box=historyCardRect(i,rc.right);
            if (box.bottom<0 || box.top>rc.bottom) continue;
            fill(dc,box,highContrast?GetSysColor(COLOR_WINDOW):shell);
            if (!highContrast && !c.pixels.empty()) {
                BITMAPINFO info={}; info.bmiHeader.biSize=sizeof(BITMAPINFOHEADER);
                info.bmiHeader.biWidth=c.width; info.bmiHeader.biHeight=-c.height;
                info.bmiHeader.biPlanes=1; info.bmiHeader.biBitCount=32; info.bmiHeader.biCompression=BI_RGB;
                SetStretchBltMode(dc,HALFTONE); SetBrushOrgEx(dc,0,0,nullptr);
                int sourceWidth=c.width, sourceHeight=c.height;
                double aspect=double(box.right-box.left)/(box.bottom-box.top);
                if(double(sourceWidth)/sourceHeight>aspect) sourceWidth=int(sourceHeight*aspect);
                else sourceHeight=int(sourceWidth/aspect);
                StretchDIBits(dc,box.left,box.top,box.right-box.left,box.bottom-box.top,(c.width-sourceWidth)/2,(c.height-sourceHeight)/2,sourceWidth,sourceHeight,
                              c.pixels.data(),&info,DIB_RGB_COLORS,SRCCOPY);
            }
            RECT caption={box.left+1,box.bottom-S(60),box.right-1,box.bottom-1};
            fill(dc,caption,highContrast?GetSysColor(COLOR_WINDOW):paper);
            RECT title={box.left+S(12),caption.top+S(7),box.right-S(12),caption.top+S(30)};
            SelectObject(dc,font); SetTextColor(dc,highContrast?GetSysColor(COLOR_WINDOWTEXT):ink);
            std::wstring name=c.name.empty()?L"遠端電腦":c.name;
            DrawTextW(dc,name.c_str(),-1,&title,DT_SINGLELINE | DT_END_ELLIPSIS | DT_NOPREFIX);
            std::wstring id=wide(c.id.c_str());
            if(id.size()==10) { id.insert(7,L" "); id.insert(4,L" "); id.insert(1,L" "); }
            if(!c.password.empty()) id+=L"　· 已儲存密碼";
            if(c.allowAI) id+=L" · AI";
            title.top+=S(24); title.bottom=box.bottom-S(5);
            SelectObject(dc,smallFont); SetTextColor(dc,highContrast?GetSysColor(COLOR_WINDOWTEXT):muted);
            DrawTextW(dc,id.c_str(),-1,&title,DT_SINGLELINE | DT_END_ELLIPSIS | DT_NOPREFIX);
            SetDCBrushColor(dc,i==historySelected?blue:edge);
            FrameRect(dc,&box,(HBRUSH)GetStockObject(DC_BRUSH));
            if(GetFocus()==h && i==historySelected) { InflateRect(&box,-S(3),-S(3)); DrawFocusRect(dc,&box); }
        }
        BitBlt(target,0,0,rc.right,rc.bottom,dc,0,0,SRCCOPY);
        SelectObject(dc,previous); DeleteObject(bitmap); DeleteDC(dc); EndPaint(h,&ps); return 0;
    }
    case WM_LBUTTONDOWN: {
        SetFocus(h); historySelected=historyHit({GET_X_LPARAM(l),GET_Y_LPARAM(l)});
        InvalidateRect(h,nullptr,FALSE); return 0;
    }
    case WM_LBUTTONUP:
        if (historySelected==historyHit({GET_X_LPARAM(l),GET_Y_LPARAM(l)})) historyConnect(historySelected);
        return 0;
    case WM_CONTEXTMENU: {
        POINT at={GET_X_LPARAM(l),GET_Y_LPARAM(l)};
        int index=historySelected;
        if(at.x==-1 && at.y==-1) {
            RECT rc; GetClientRect(h,&rc); RECT box=historyCardRect(std::max(0,index),rc.right);
            at={box.left+S(20),box.top+S(20)}; ClientToScreen(h,&at);
        } else { POINT local=at; ScreenToClient(h,&local); index=historyHit(local); }
        historyMenu(index,at); return 0;
    }
    case WM_MOUSEWHEEL: historyScrollTo(historyScroll-GET_WHEEL_DELTA_WPARAM(w)*S(60)/WHEEL_DELTA); return 0;
    case WM_VSCROLL: {
        SCROLLINFO info={sizeof(info),SIF_TRACKPOS}; GetScrollInfo(h,SB_VERT,&info);
        int pos=historyScroll; RECT rc; GetClientRect(h,&rc);
        switch(LOWORD(w)) {
        case SB_LINEUP: pos-=S(40); break; case SB_LINEDOWN: pos+=S(40); break;
        case SB_PAGEUP: pos-=rc.bottom; break; case SB_PAGEDOWN: pos+=rc.bottom; break;
        case SB_THUMBTRACK: case SB_THUMBPOSITION: pos=info.nTrackPos; break;
        }
        historyScrollTo(pos); return 0;
    }
    case WM_SETFOCUS: if(historySelected<0 && !historyCards.empty()) historySelected=0; InvalidateRect(h,nullptr,FALSE); return 0;
    case WM_KILLFOCUS: InvalidateRect(h,nullptr,FALSE); return 0;
    case WM_GETDLGCODE: return DLGC_WANTARROWS;
    case WM_KEYDOWN: {
        if(w==VK_RETURN || w==VK_SPACE) { historyConnect(historySelected); return 0; }
        RECT rc; GetClientRect(h,&rc); int next=historySelected;
        if(w==VK_LEFT) --next; else if(w==VK_RIGHT) ++next;
        else if(w==VK_UP) next-=historyColumns(rc.right); else if(w==VK_DOWN) next+=historyColumns(rc.right);
        else if(w==VK_HOME) next=0; else if(w==VK_END) next=int(historyCards.size())-1; else break;
        if(!historyCards.empty()) {
            historySelected=std::clamp(next,0,int(historyCards.size())-1);
            RECT box=historyCardRect(historySelected,rc.right);
            historyScrollTo(historyScroll+(box.top<0?box.top:box.bottom>rc.bottom?box.bottom-rc.bottom:0));
        }
        return 0;
    }
    }
    return DefWindowProcW(h,msg,w,l);
}
extern "C" void ND_HistoryBegin() { pendingHistory.clear(); }
extern "C" void ND_HistoryAdd(const char *server,const char *id,const char *name,const char *password,const unsigned char *pixels,int width,int height,int allowAI) {
    if(pendingHistory.size()>=100) return;
    HistoryCard c; c.server=server; c.id=id; c.name=wide(name); c.password=wide(password); c.allowAI=allowAI!=0;
    if(pixels && width>0 && height>0 && width<=480 && height<=270) {
        c.width=width; c.height=height; c.pixels.assign(pixels,pixels+width*height*4);
    }
    pendingHistory.push_back(std::move(c));
}
extern "C" void ND_HistoryEnd() {
    std::string selected=historySelected>=0 && historySelected<int(historyCards.size())?historyCards[historySelected].id:"";
    historyCards.swap(pendingHistory); pendingHistory.clear(); historySelected=-1;
    for(int i=0;i<int(historyCards.size());++i) if(historyCards[i].id==selected) historySelected=i;
    if(historyPane) historyScrollTo(historyScroll);
}
