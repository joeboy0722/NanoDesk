#pragma once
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
    char text[8192];
} NDEvent;
unsigned long long ND_TraceFrame(const char*,unsigned long long);
void ND_VideoOpen(const char*,unsigned long long);
void ND_VideoClose(const char*,unsigned long long);
int ND_VideoPublish(const char*,unsigned long long,void*);
unsigned long long ND_TestShownFrame(const char*);
unsigned long long ND_TestPendingVideo(const char*);
unsigned long long ND_TestVideoPool(const char*);
int ND_Init(void);
void ND_KeySupported(int,int);
void ND_InputTag(uintptr_t);
int ND_TestKeyboard(int,int,int,uintptr_t);
void ND_TestInputForeground(uintptr_t);
void ND_TestFullscreen(const char*);
int ND_TestMCPBorderReady(const char*);
int ND_Wallpaper(unsigned char*, int, int);
void ND_HistoryBegin(void);
void ND_HistoryAdd(const char*,const char*,const char*,const char*,const unsigned char*,int,int,int);
void ND_HistoryEnd(void);
int ND_Poll(NDEvent *);
void ND_MainText(int which, const char *text);
void ND_Settings(const char *server, const char *ca, int unattended, const char *v, const char *s,
                 const char *a, int64_t limit, int clipboard, int relay, int tlsOnly, int locked,
                 int fullRemoteAuth, int autoResumeHeartbeat, int globalPort, int sessionPort, const char *dualMCPConfig);
void ND_DesktopService(int,int,int,int,const char*);
void ND_InboundBegin(void);
void ND_InboundAdd(const char *session, const char *device, const char *role, int controller);
void ND_InboundEnd(void);
void ND_ChatText(const char *session, const char *message, int local);
int ND_IsActive(const char *session);
int ND_BindSession(const char *pending, const char *session);
void ND_Open(const char *session, const char *id);
void ND_RemoteText(const char *session, const char *text);
void ND_Authenticated(const char *session, int role);
void ND_Monitor(const char *session, int index, int number, int width, int height, int primary, int selected);
void ND_ClearMonitors(const char *session);
void ND_Clipboard(const char *session, int enabled);
void ND_RemoteOS(const char *session, const char *osName);
void ND_Control(const char *session, int isController, int localActive);
void ND_Approval(const char *session, const char *request, const char *identity);
void ND_CloseApproval(const char *session);
void ND_Close(const char *session);
void ND_RequestClose(const char *session);
void ND_MCP(const char*,const char*,const char*,int,int,int);
void ND_WorkBegin(const char*,int,const char*);
void ND_WorkAdd(const char*,const char*,const char*,const char*,const char*);
void ND_WorkDetail(const char*,const char*);
void ND_Forget(const char *session);
void ND_Error(const char *text);
int ND_Frame(const char *session, const unsigned char *data, int length);
void ND_Panel(const char *session, const char *text, int members);
void ND_Laser(const char *session, const char *id, const char *name, const char *color, double x, double y);
int ND_TestShowWindow(void);
int ND_TestTray(int);
unsigned long long ND_TestPaintCount(const char*);
unsigned long long ND_TestPresentCount(const char*);
void ND_TestDecoderTrace(void*, unsigned long long);
void *ND_TestDecoderCreate(void);
int ND_TestDecoderFeed(void *, const unsigned char *, int, int *, int *);
int ND_TestDecoderBackpressure();
void ND_TestDecoderClose(void *);
void ND_DecoderReset(void *);
void ND_SourceState(const char*,int);
void ND_CursorShape(const char *session, const char *shape);
void ND_TestVideoWindow(const char*,int);
int ND_TestText(unsigned char*,int,int);
unsigned char* ND_DecoderPixels(void*);
void ND_ShowQR(const char *matrix, int size, const char *summary);
int ND_Confirm(const char *title, const char *message);
#ifdef __cplusplus
}
#endif
