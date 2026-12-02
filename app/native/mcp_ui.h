// Included after the common UI helpers. All functions run on the UI thread.
#include "work_ui.h"
static void stopMCP(Remote *r) {
    r->mcpActive=false;
    if(r->mcpBorder) ShowWindow(r->mcpBorder,SW_HIDE);
    events.erase(std::remove_if(events.begin(),events.end(),[&](const NDEvent &e){
        return std::string(e.session)==r->sid && ((e.kind>=20 && e.kind<=25)||e.kind==30);
    }),events.end());
    push(53,r->sid);
}
static LRESULT CALLBACK mcpBorderProc(HWND h,UINT msg,WPARAM w,LPARAM l) {
    if(msg==WM_NCHITTEST) return HTTRANSPARENT;
    if(msg==WM_MOUSEACTIVATE) return MA_NOACTIVATE;
    if(msg==WM_ERASEBKGND) return 1;
    if(msg==WM_PAINT) {
        PAINTSTRUCT ps; BeginPaint(h,&ps);
        EndPaint(h,&ps);return 0;
    }
    return DefWindowProcW(h,msg,w,l);
}
// A per-pixel alpha layered sibling is composed above the Direct3D viewport.
// GDI painting on a transparent child can be covered by swap-chain presents.
static void layoutMCPBorder(Remote *r) {
    if (!r->mcpBorder || !r->mcpActive) return;
    RECT rc; GetClientRect(r->hwnd, &rc);
    int width=rc.right, height=rc.bottom;
    if(width<=0 || height<=0) return;
    SetWindowPos(r->mcpBorder,HWND_TOP,0,0,width,height,SWP_NOACTIVATE);
    if(r->mcpBorderWidth==width && r->mcpBorderHeight==height) return;
    BITMAPINFO info={};
    info.bmiHeader.biSize=sizeof(BITMAPINFOHEADER);
    info.bmiHeader.biWidth=width; info.bmiHeader.biHeight=-height;
    info.bmiHeader.biPlanes=1; info.bmiHeader.biBitCount=32;
    info.bmiHeader.biCompression=BI_RGB;
    void *bits=nullptr;
    HDC dc=CreateCompatibleDC(nullptr);
    HBITMAP bitmap=CreateDIBSection(dc,&info,DIB_RGB_COLORS,&bits,nullptr,0);
    if(!bitmap || !bits) { if(bitmap)DeleteObject(bitmap); DeleteDC(dc); return; }
    HGDIOBJ previous=SelectObject(dc,bitmap);
    auto pixels=static_cast<unsigned long*>(bits);
    std::fill(pixels,pixels+size_t(width)*height,0UL);
    int thickness=std::max(1,S(14));
    for(int y=0;y<height;y++) {
        for(int x=0;x<width;x++) {
            int distance=std::min(std::min(x,width-1-x),std::min(y,height-1-y));
            if(distance>=thickness) continue;
            double fade=1.0-double(distance)/thickness;
            unsigned alpha=unsigned(235*fade*fade);
            // UpdateLayeredWindow requires premultiplied BGRA.
            pixels[size_t(y)*width+x]=(alpha<<24)|(alpha<<16)|((196*alpha/255)<<8)|(20*alpha/255);
        }
    }
    POINT origin={0,0}, destination={0,0}; ClientToScreen(r->hwnd,&destination);
    SIZE size={width,height}; BLENDFUNCTION blend={AC_SRC_OVER,0,255,AC_SRC_ALPHA};
    if(UpdateLayeredWindow(r->mcpBorder,nullptr,&destination,&size,dc,&origin,0,&blend,ULW_ALPHA)) {
        r->mcpBorderWidth=width; r->mcpBorderHeight=height;
    }
    SelectObject(dc,previous); DeleteObject(bitmap); DeleteDC(dc);
}
extern "C" int ND_TestMCPBorderReady(const char *sid) {
    auto it=remotes.find(sid);
    return it!=remotes.end() && it->second->mcpBorderWidth>0 && it->second->mcpBorderHeight>0;
}
static LRESULT CALLBACK mcpProc(HWND h,UINT msg,WPARAM w,LPARAM l) {
    Remote *r=(Remote*)GetWindowLongPtrW(h,GWLP_USERDATA);
    if(LRESULT themed=themeMessage(h,msg,w,l))return themed;
    if(msg==WM_DRAWITEM){drawButton((DRAWITEMSTRUCT*)l);return TRUE;}
    if(msg==WM_CLOSE){ShowWindow(h,SW_HIDE);return 0;}
    if(r && msg==WM_COMMAND){
        int id=LOWORD(w);
        if(id==601){
            std::wstring port=text(GetDlgItem(h,600));wchar_t *end=nullptr;long n=wcstol(port.c_str(),&end,10);
            if(port.empty()||!end||*end||n<0||n>65535){ND_Error("Port 請輸入 0 到 65535；0 為自動選擇");return 0;}
            push(50,r->sid,"",int(n));EnableWindow(GetDlgItem(h,601),FALSE);
        }
        if(id==602)push(51,r->sid);
        if(id==603||id==604){push(52,r->sid,"",id==603);EnableWindow(GetDlgItem(h,603),FALSE);EnableWindow(GetDlgItem(h,604),FALSE);}
        if(id==605)stopMCP(r);
        if(id==606)push(2,"",utf8(r->mcpConnection));
        return 0;
    }
    return DefWindowProcW(h,msg,w,l);
}
static void openMCP(Remote *r){
    if(!r->authenticated||r->ended){ND_Error("請先完成遠端連線與授權");return;}
    if(!r->mcpWindow){
        r->mcpWindow=CreateWindowExW(WS_EX_DLGMODALFRAME,L"NDMCP",(L"NanoDesk MCP — "+r->targetID).c_str(),
            WS_OVERLAPPED|WS_CAPTION|WS_SYSMENU, CW_USEDEFAULT,CW_USEDEFAULT,S(640),S(500),hostOf(r),nullptr,instance,nullptr);
        HWND h=r->mcpWindow;SetWindowLongPtrW(h,GWLP_USERDATA,(LONG_PTR)r);
        label(h,L"僅允許 127.0.0.1；每個遠端分頁各自提供 MCP。",20,16,590,24);
        label(h,L"Port（0 = 自動）",20,50,155,26);
        control(h,L"EDIT",L"0",WS_TABSTOP|WS_BORDER|ES_NUMBER,600,180,48,120,28);
        control(h,L"BUTTON",L"啟用 MCP",WS_TABSTOP,601,320,48,130,28);
        control(h,L"BUTTON",L"關閉 MCP",WS_TABSTOP,602,465,48,130,28);
        control(h,L"EDIT",L"",WS_BORDER|ES_READONLY|ES_MULTILINE|ES_AUTOVSCROLL|WS_VSCROLL,607,20,92,575,180);
        control(h,L"BUTTON",L"複製連線設定",WS_TABSTOP,606,20,280,160,30);
        control(h,L"STATIC",L"",0,608,20,324,575,44);
        control(h,L"BUTTON",L"允許 AI 控制",WS_TABSTOP,603,20,380,170,34);
        control(h,L"BUTTON",L"拒絕申請",WS_TABSTOP,604,205,380,150,34);
        control(h,L"BUTTON",L"停止控制（Esc）",WS_TABSTOP,605,370,380,200,34);
    }
    HWND h=r->mcpWindow;
    SetWindowTextW(GetDlgItem(h,607),r->mcpConnection.c_str());
    SetWindowTextW(GetDlgItem(h,608),r->mcpState.c_str());
    EnableWindow(GetDlgItem(h,601),!r->mcpEnabled);
    ShowWindow(h,SW_SHOW);SetForegroundWindow(h);
}
extern "C" void ND_MCP(const char *sid,const char *connection,const char *status,int active,int enabled,int pending){
    auto it=remotes.find(sid);if(it==remotes.end())return;Remote *r=it->second.get();
    r->mcpActive=active!=0;r->mcpEnabled=enabled!=0;r->mcpConnection=wide(connection);r->mcpState=wide(status);
    if(r->mcpActive && !r->mcpBorder){
        r->mcpBorder=CreateWindowExW(WS_EX_LAYERED|WS_EX_TRANSPARENT|WS_EX_NOACTIVATE,L"NDMCPBorder",L"AI 正在控制",WS_CHILD,0,0,1,1,r->hwnd,nullptr,instance,nullptr);
    }
    if(r->mcpBorder){layout(r);ShowWindow(r->mcpBorder,r->mcpActive?SW_SHOWNOACTIVATE:SW_HIDE);}
    if(r->mcpActive){
        events.erase(std::remove_if(events.begin(),events.end(),[&](const NDEvent &e){return std::string(e.session)==r->sid && ((e.kind>=20&&e.kind<=25)||e.kind==30);}),events.end());
        r->buttonsDown=0;if(GetCapture()==r->canvas)ReleaseCapture();
    }
    if(pending)openMCP(r);
    if(r->mcpWindow){
        HWND h=r->mcpWindow;
        SetWindowTextW(GetDlgItem(h,607),r->mcpConnection.c_str());SetWindowTextW(GetDlgItem(h,608),r->mcpState.c_str());
        EnableWindow(GetDlgItem(h,601),!enabled);EnableWindow(GetDlgItem(h,602),enabled);
        EnableWindow(GetDlgItem(h,603),pending);EnableWindow(GetDlgItem(h,604),pending);EnableWindow(GetDlgItem(h,605),active);
    }
}
extern "C" void ND_RequestClose(const char *sid){auto it=remotes.find(sid);if(it!=remotes.end()&&it->second->hwnd)SendMessageW(it->second->hwnd,WM_CLOSE,0,0);}
