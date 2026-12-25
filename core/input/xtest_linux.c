//go:build linux && !android && cgo

#include "xtest_linux.h"
#include <X11/Xlib.h>
#include <X11/keysym.h>
#include <X11/extensions/XTest.h>
#include <dlfcn.h>
#include <stdlib.h>

typedef struct {
    void* libX11;
    void* libXtst;
    Status (*pXInitThreads)(void);
    Display* (*pXOpenDisplay)(const char*);
    int (*pXCloseDisplay)(Display*);
    int (*pXDefaultScreen)(Display*);
    int (*pXFlush)(Display*);
    KeyCode (*pXKeysymToKeycode)(Display*, KeySym);
    Bool (*pXTestQueryExtension)(Display*, int*, int*, int*, int*);
    int (*pXTestFakeMotionEvent)(Display*, int, int, int, unsigned long);
    int (*pXTestFakeButtonEvent)(Display*, unsigned int, Bool, unsigned long);
    int (*pXTestFakeKeyEvent)(Display*, unsigned int, Bool, unsigned long);
    Display* dpy;
    int screen;
} XTestCtx;

void* ND_XTestCreate(void) {
    XTestCtx* c = (XTestCtx*)calloc(1, sizeof(XTestCtx));
    if (!c) return NULL;
    c->libX11 = dlopen("libX11.so.6", RTLD_LAZY | RTLD_LOCAL);
    c->libXtst = dlopen("libXtst.so.6", RTLD_LAZY | RTLD_LOCAL);
    if (!c->libX11 || !c->libXtst) {
        ND_XTestDestroy(c);
        return NULL;
    }
    c->pXInitThreads = (Status (*)(void))dlsym(c->libX11, "XInitThreads");
    c->pXOpenDisplay = (Display* (*)(const char*))dlsym(c->libX11, "XOpenDisplay");
    c->pXCloseDisplay = (int (*)(Display*))dlsym(c->libX11, "XCloseDisplay");
    c->pXDefaultScreen = (int (*)(Display*))dlsym(c->libX11, "XDefaultScreen");
    c->pXFlush = (int (*)(Display*))dlsym(c->libX11, "XFlush");
    c->pXKeysymToKeycode = (KeyCode (*)(Display*, KeySym))dlsym(c->libX11, "XKeysymToKeycode");
    c->pXTestQueryExtension = (Bool (*)(Display*, int*, int*, int*, int*))dlsym(c->libXtst, "XTestQueryExtension");
    c->pXTestFakeMotionEvent = (int (*)(Display*, int, int, int, unsigned long))dlsym(c->libXtst, "XTestFakeMotionEvent");
    c->pXTestFakeButtonEvent = (int (*)(Display*, unsigned int, Bool, unsigned long))dlsym(c->libXtst, "XTestFakeButtonEvent");
    c->pXTestFakeKeyEvent = (int (*)(Display*, unsigned int, Bool, unsigned long))dlsym(c->libXtst, "XTestFakeKeyEvent");
    if (!c->pXOpenDisplay || !c->pXCloseDisplay || !c->pXTestQueryExtension || !c->pXTestFakeKeyEvent) {
        ND_XTestDestroy(c);
        return NULL;
    }

    if (c->pXInitThreads) c->pXInitThreads();
    Display* dpy = c->pXOpenDisplay(NULL);
    if (!dpy) {
        ND_XTestDestroy(c);
        return NULL;
    }
    int ev = 0, err = 0, maj = 0, min = 0;
    if (!c->pXTestQueryExtension(dpy, &ev, &err, &maj, &min)) {
        c->pXCloseDisplay(dpy);
        ND_XTestDestroy(c);
        return NULL;
    }
    c->dpy = dpy;
    c->screen = c->pXDefaultScreen(dpy);
    return c;
}

void ND_XTestDestroy(void* ctx) {
    XTestCtx* c = (XTestCtx*)ctx;
    if (!c) return;
    if (c->dpy && c->pXCloseDisplay) c->pXCloseDisplay(c->dpy);
    if (c->libXtst) dlclose(c->libXtst);
    if (c->libX11) dlclose(c->libX11);
    free(c);
}

int ND_XTestMoveAbsolute(void* ctx, int x, int y) {
    XTestCtx* c = (XTestCtx*)ctx;
    if (!c || !c->dpy) return -1;
    c->pXTestFakeMotionEvent(c->dpy, c->screen, x, y, CurrentTime);
    c->pXFlush(c->dpy);
    return 0;
}

int ND_XTestMouseButton(void* ctx, int button, int down) {
    XTestCtx* c = (XTestCtx*)ctx;
    if (!c || !c->dpy || button <= 0) return -1;
    c->pXTestFakeButtonEvent(c->dpy, (unsigned int)button, down ? True : False, CurrentTime);
    c->pXFlush(c->dpy);
    return 0;
}

int ND_XTestKeySym(void* ctx, unsigned long keysym, int down) {
    XTestCtx* c = (XTestCtx*)ctx;
    if (!c || !c->dpy || keysym == 0) return -1;
    KeyCode kc = c->pXKeysymToKeycode(c->dpy, (KeySym)keysym);
    if (kc == 0) return -2;
    c->pXTestFakeKeyEvent(c->dpy, (unsigned int)kc, down ? True : False, CurrentTime);
    c->pXFlush(c->dpy);
    return 0;
}

int ND_XTestTypeASCII(void* ctx, unsigned char ch) {
    XTestCtx* c = (XTestCtx*)ctx;
    if (!c || !c->dpy) return -1;
    KeySym ks = (KeySym)ch;
    if (ch == '\n' || ch == '\r') ks = XK_Return;
    else if (ch == '\t') ks = XK_Tab;
    KeyCode kc = c->pXKeysymToKeycode(c->dpy, ks);
    if (kc == 0) return -2;
    int need_shift = (ch >= 'A' && ch <= 'Z') ||
                     ch == '!' || ch == '@' || ch == '#' || ch == '$' || ch == '%' ||
                     ch == '^' || ch == '&' || ch == '*' || ch == '(' || ch == ')' ||
                     ch == '_' || ch == '+' || ch == '{' || ch == '}' || ch == '|' ||
                     ch == ':' || ch == '"' || ch == '<' || ch == '>' || ch == '?' || ch == '~';
    KeyCode shift_kc = c->pXKeysymToKeycode(c->dpy, XK_Shift_L);
    if (need_shift && shift_kc != 0) {
        c->pXTestFakeKeyEvent(c->dpy, (unsigned int)shift_kc, True, CurrentTime);
    }
    c->pXTestFakeKeyEvent(c->dpy, (unsigned int)kc, True, CurrentTime);
    c->pXTestFakeKeyEvent(c->dpy, (unsigned int)kc, False, CurrentTime);
    if (need_shift && shift_kc != 0) {
        c->pXTestFakeKeyEvent(c->dpy, (unsigned int)shift_kc, False, CurrentTime);
    }
    c->pXFlush(c->dpy);
    return 0;
}
