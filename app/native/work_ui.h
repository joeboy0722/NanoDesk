static LRESULT CALLBACK workProc(HWND h,UINT msg,WPARAM w,LPARAM l){
    Remote *r=(Remote*)GetWindowLongPtrW(h,GWLP_USERDATA);
    if(LRESULT themed=themeMessage(h,msg,w,l))return themed;
    if(msg==WM_CLOSE){ShowWindow(h,SW_HIDE);return 0;}
    if(r&&msg==WM_COMMAND){
        int id=LOWORD(w);
        if(id==701)push(54,r->sid);
        if(id==707)push(57,r->sid);
        if(id>=702&&id<=706){
            int index=(int)SendMessageW(GetDlgItem(h,700),LB_GETCURSEL,0,0);
            if(index>=0&&index<(int)r->workIDs.size()){
                const char *actions[]={"pause","resume","cancel","output","remove"};
                push(56,r->sid,std::string("{\"id\":")+escape(wide(r->workIDs[index].c_str()))+",\"kind\":"+escape(wide(r->workKinds[index].c_str()))+",\"action\":"+escape(wide(actions[id-702]))+"}");
            }
        }
        return 0;
    }
    return DefWindowProcW(h,msg,w,l);
}
extern "C" void ND_WorkBegin(const char *sid,int closing,const char *notice){
    auto it=remotes.find(sid);if(it==remotes.end())return;Remote *r=it->second.get();
    if(!r->workWindow){
        HWND h=CreateWindowExW(WS_EX_DLGMODALFRAME,L"NDWork",L"NanoDesk 工作清單",WS_OVERLAPPED|WS_CAPTION|WS_SYSMENU,CW_USEDEFAULT,CW_USEDEFAULT,S(780),S(640),hostOf(r),nullptr,instance,nullptr);
        if(!h)return;r->workWindow=h;SetWindowLongPtrW(h,GWLP_USERDATA,(LONG_PTR)r);
        control(h,L"STATIC",L"",0,708,16,12,730,68);
        control(h,L"LISTBOX",L"",WS_BORDER|WS_VSCROLL|LBS_NOTIFY,700,16,84,730,210);
        const wchar_t *names[]={L"重新整理",L"暫停傳輸",L"繼續傳輸",L"停止／取消",L"Shell 輸出",L"清除已結束"};
        for(int i=0;i<6;i++)control(h,L"BUTTON",names[i],WS_TABSTOP,701+i,16+i*122,310,112,32);
        control(h,L"EDIT",L"",WS_BORDER|ES_READONLY|ES_MULTILINE|ES_AUTOVSCROLL|WS_VSCROLL,709,16,356,730,170);
        control(h,L"BUTTON",L"保留其餘工作並關閉 MCP",WS_TABSTOP,707,390,546,350,34);
    }
    HWND h=r->workWindow;r->workIDs.clear();r->workKinds.clear();SendMessageW(GetDlgItem(h,700),LB_RESETCONTENT,0,0);
    SetWindowTextW(GetDlgItem(h,708),wide(notice).c_str());EnableWindow(GetDlgItem(h,707),closing);
    ShowWindow(h,SW_SHOW);SetForegroundWindow(h);
}
extern "C" void ND_WorkAdd(const char *sid,const char *id,const char *kind,const char *state,const char *labelText){
    auto it=remotes.find(sid);if(it==remotes.end())return;Remote *r=it->second.get();if(!r->workWindow)return;
    r->workIDs.emplace_back(id);r->workKinds.emplace_back(kind);
    std::wstring row=wide(kind)+L" · "+wide(state)+L" · "+wide(labelText)+L" · "+wide(id);
    SendMessageW(GetDlgItem(r->workWindow,700),LB_ADDSTRING,0,(LPARAM)row.c_str());
}
extern "C" void ND_WorkDetail(const char *sid,const char *detail){auto it=remotes.find(sid);if(it!=remotes.end()&&it->second->workWindow)SetWindowTextW(GetDlgItem(it->second->workWindow,709),wide(detail).c_str());}
