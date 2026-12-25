//go:build linux && !android && cgo

#include "x11_linux.h"
#include <X11/Xlib.h>
#include <X11/Xutil.h>
#include <X11/extensions/XShm.h>
#include <X11/extensions/Xrandr.h>
#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ipc.h>
#include <sys/shm.h>

#define MAX_X11_MONITORS 16

typedef struct {
    void* libX11;
    void* libXext;
    void* libXrandr;
    Status (*pXInitThreads)(void);
    Display* (*pXOpenDisplay)(const char*);
    int (*pXCloseDisplay)(Display*);
    int (*pXDefaultScreen)(Display*);
    Window (*pXRootWindow)(Display*, int);
    Visual* (*pXDefaultVisual)(Display*, int);
    int (*pXDefaultDepth)(Display*, int);
    int (*pXDisplayWidth)(Display*, int);
    int (*pXDisplayHeight)(Display*, int);
    int (*pXSync)(Display*, Bool);
    int (*(*pXSetErrorHandler)(int (*)(Display*, XErrorEvent*)))(Display*, XErrorEvent*);
    XImage* (*pXGetImage)(Display*, Drawable, int, int, unsigned int, unsigned int, unsigned long, int);

    Bool (*pXShmQueryExtension)(Display*);
    XImage* (*pXShmCreateImage)(Display*, Visual*, unsigned int, int, char*, XShmSegmentInfo*, unsigned int, unsigned int);
    Bool (*pXShmAttach)(Display*, XShmSegmentInfo*);
    Bool (*pXShmDetach)(Display*, XShmSegmentInfo*);
    Bool (*pXShmGetImage)(Display*, Drawable, XImage*, int, int, unsigned long);

    Bool (*pXRRQueryExtension)(Display*, int*, int*);
    XRRScreenResources* (*pXRRGetScreenResourcesCurrent)(Display*, Window);
    void (*pXRRFreeScreenResources)(XRRScreenResources*);
    RROutput (*pXRRGetOutputPrimary)(Display*, Window);
    XRROutputInfo* (*pXRRGetOutputInfo)(Display*, XRRScreenResources*, RROutput);
    void (*pXRRFreeOutputInfo)(XRROutputInfo*);
    XRRCrtcInfo* (*pXRRGetCrtcInfo)(Display*, XRRScreenResources*, RRCrtc);
    void (*pXRRFreeCrtcInfo)(XRRCrtcInfo*);

    Display* dpy;
    Window root;
    int screen;
    int use_shm;
    XShmSegmentInfo shminfo;
    XImage* shm_img;
    int shm_w;
    int shm_h;
    int shm_attached;
    NDX11Monitor monitors[MAX_X11_MONITORS];
    int monitor_count;
} X11CapCtx;

static int x11_error_flag = 0;
static int x11_err_handler(Display* d, XErrorEvent* e) {
    (void)d;
    (void)e;
    x11_error_flag = 1;
    return 0;
}

static int load_x11_syms(X11CapCtx* c) {
    c->libX11 = dlopen("libX11.so.6", RTLD_LAZY | RTLD_LOCAL);
    if (!c->libX11) return 0;
    c->pXInitThreads = (Status (*)(void))dlsym(c->libX11, "XInitThreads");
    c->pXOpenDisplay = (Display* (*)(const char*))dlsym(c->libX11, "XOpenDisplay");
    c->pXCloseDisplay = (int (*)(Display*))dlsym(c->libX11, "XCloseDisplay");
    c->pXDefaultScreen = (int (*)(Display*))dlsym(c->libX11, "XDefaultScreen");
    c->pXRootWindow = (Window (*)(Display*, int))dlsym(c->libX11, "XRootWindow");
    c->pXDefaultVisual = (Visual* (*)(Display*, int))dlsym(c->libX11, "XDefaultVisual");
    c->pXDefaultDepth = (int (*)(Display*, int))dlsym(c->libX11, "XDefaultDepth");
    c->pXDisplayWidth = (int (*)(Display*, int))dlsym(c->libX11, "XDisplayWidth");
    c->pXDisplayHeight = (int (*)(Display*, int))dlsym(c->libX11, "XDisplayHeight");
    c->pXSync = (int (*)(Display*, Bool))dlsym(c->libX11, "XSync");
    c->pXSetErrorHandler = (int (*(*)(int (*)(Display*, XErrorEvent*)))(Display*, XErrorEvent*))dlsym(c->libX11, "XSetErrorHandler");
    c->pXGetImage = (XImage* (*)(Display*, Drawable, int, int, unsigned int, unsigned int, unsigned long, int))dlsym(c->libX11, "XGetImage");
    if (!c->pXOpenDisplay || !c->pXCloseDisplay || !c->pXGetImage) return 0;

    c->libXext = dlopen("libXext.so.6", RTLD_LAZY | RTLD_LOCAL);
    if (c->libXext) {
        c->pXShmQueryExtension = (Bool (*)(Display*))dlsym(c->libXext, "XShmQueryExtension");
        c->pXShmCreateImage = (XImage* (*)(Display*, Visual*, unsigned int, int, char*, XShmSegmentInfo*, unsigned int, unsigned int))dlsym(c->libXext, "XShmCreateImage");
        c->pXShmAttach = (Bool (*)(Display*, XShmSegmentInfo*))dlsym(c->libXext, "XShmAttach");
        c->pXShmDetach = (Bool (*)(Display*, XShmSegmentInfo*))dlsym(c->libXext, "XShmDetach");
        c->pXShmGetImage = (Bool (*)(Display*, Drawable, XImage*, int, int, unsigned long))dlsym(c->libXext, "XShmGetImage");
    }

    c->libXrandr = dlopen("libXrandr.so.2", RTLD_LAZY | RTLD_LOCAL);
    if (c->libXrandr) {
        c->pXRRQueryExtension = (Bool (*)(Display*, int*, int*))dlsym(c->libXrandr, "XRRQueryExtension");
        c->pXRRGetScreenResourcesCurrent = (XRRScreenResources* (*)(Display*, Window))dlsym(c->libXrandr, "XRRGetScreenResourcesCurrent");
        c->pXRRFreeScreenResources = (void (*)(XRRScreenResources*))dlsym(c->libXrandr, "XRRFreeScreenResources");
        c->pXRRGetOutputPrimary = (RROutput (*)(Display*, Window))dlsym(c->libXrandr, "XRRGetOutputPrimary");
        c->pXRRGetOutputInfo = (XRROutputInfo* (*)(Display*, XRRScreenResources*, RROutput))dlsym(c->libXrandr, "XRRGetOutputInfo");
        c->pXRRFreeOutputInfo = (void (*)(XRROutputInfo*))dlsym(c->libXrandr, "XRRFreeOutputInfo");
        c->pXRRGetCrtcInfo = (XRRCrtcInfo* (*)(Display*, XRRScreenResources*, RRCrtc))dlsym(c->libXrandr, "XRRGetCrtcInfo");
        c->pXRRFreeCrtcInfo = (void (*)(XRRCrtcInfo*))dlsym(c->libXrandr, "XRRFreeCrtcInfo");
    }
    return 1;
}

static void release_shm(X11CapCtx* c) {
    if (!c) return;
    if (c->shm_attached && c->dpy && c->pXShmDetach) {
        c->pXShmDetach(c->dpy, &c->shminfo);
        c->shm_attached = 0;
    }
    if (c->shm_img) {
        c->shm_img->f.destroy_image(c->shm_img);
        c->shm_img = NULL;
    }
    if (c->shminfo.shmaddr && c->shminfo.shmaddr != (char*)-1) {
        shmdt(c->shminfo.shmaddr);
        c->shminfo.shmaddr = NULL;
    }
    if (c->shminfo.shmid >= 0) {
        shmctl(c->shminfo.shmid, IPC_RMID, NULL);
        c->shminfo.shmid = -1;
    }
    c->shm_w = 0;
    c->shm_h = 0;
}

static int ensure_shm(X11CapCtx* c, int w, int h) {
    if (!c->use_shm || !c->pXShmCreateImage || !c->pXShmAttach || !c->pXShmGetImage) return 0;
    if (c->shm_img && c->shm_w == w && c->shm_h == h) return 1;
    release_shm(c);

    Visual* vis = c->pXDefaultVisual(c->dpy, c->screen);
    int depth = c->pXDefaultDepth(c->dpy, c->screen);
    c->shm_img = c->pXShmCreateImage(c->dpy, vis, (unsigned int)depth, ZPixmap, NULL, &c->shminfo, (unsigned int)w, (unsigned int)h);
    if (!c->shm_img) {
        c->use_shm = 0;
        return 0;
    }
    size_t sz = (size_t)c->shm_img->bytes_per_line * (size_t)c->shm_img->height;
    c->shminfo.shmid = shmget(IPC_PRIVATE, sz, IPC_CREAT | 0600);
    if (c->shminfo.shmid < 0) {
        c->shm_img->f.destroy_image(c->shm_img);
        c->shm_img = NULL;
        c->use_shm = 0;
        return 0;
    }
    c->shminfo.shmaddr = (char*)shmat(c->shminfo.shmid, NULL, 0);
    if (c->shminfo.shmaddr == (char*)-1) {
        shmctl(c->shminfo.shmid, IPC_RMID, NULL);
        c->shminfo.shmid = -1;
        c->shm_img->f.destroy_image(c->shm_img);
        c->shm_img = NULL;
        c->use_shm = 0;
        return 0;
    }
    c->shm_img->data = c->shminfo.shmaddr;
    c->shminfo.readOnly = False;

    x11_error_flag = 0;
    int (*old_handler)(Display*, XErrorEvent*) = c->pXSetErrorHandler(x11_err_handler);
    Status ok = c->pXShmAttach(c->dpy, &c->shminfo);
    c->pXSync(c->dpy, False);
    c->pXSetErrorHandler(old_handler);
    if (!ok || x11_error_flag) {
        c->shm_attached = 0;
        release_shm(c);
        c->use_shm = 0;
        return 0;
    }
    c->shm_attached = 1;
    c->shm_w = w;
    c->shm_h = h;
    return 1;
}

static void refresh_monitors(X11CapCtx* c) {
    c->monitor_count = 0;
    int rr_event = 0, rr_error = 0;
    if (c->pXRRQueryExtension && c->pXRRGetScreenResourcesCurrent && c->pXRRQueryExtension(c->dpy, &rr_event, &rr_error)) {
        XRRScreenResources* res = c->pXRRGetScreenResourcesCurrent(c->dpy, c->root);
        if (res) {
            RROutput primary = c->pXRRGetOutputPrimary(c->dpy, c->root);
            for (int i = 0; i < res->noutput && c->monitor_count < MAX_X11_MONITORS; i++) {
                XRROutputInfo* out = c->pXRRGetOutputInfo(c->dpy, res, res->outputs[i]);
                if (!out) continue;
                if (out->connection == RR_Connected && out->crtc != 0) {
                    XRRCrtcInfo* crtc = c->pXRRGetCrtcInfo(c->dpy, res, out->crtc);
                    if (crtc && crtc->width > 0 && crtc->height > 0) {
                        NDX11Monitor* m = &c->monitors[c->monitor_count];
                        m->index = c->monitor_count;
                        snprintf(m->device, sizeof(m->device), "%s", out->name ? out->name : "X11");
                        m->x = crtc->x;
                        m->y = crtc->y;
                        m->width = (int)crtc->width;
                        m->height = (int)crtc->height;
                        m->rotation = 0;
                        m->is_primary = (res->outputs[i] == primary) ? 1 : 0;
                        c->monitor_count++;
                    }
                    if (crtc) c->pXRRFreeCrtcInfo(crtc);
                }
                c->pXRRFreeOutputInfo(out);
            }
            c->pXRRFreeScreenResources(res);
        }
    }
    if (c->monitor_count == 0) {
        NDX11Monitor* m = &c->monitors[0];
        m->index = 0;
        snprintf(m->device, sizeof(m->device), "X11-Root");
        m->x = 0;
        m->y = 0;
        m->width = c->pXDisplayWidth(c->dpy, c->screen);
        m->height = c->pXDisplayHeight(c->dpy, c->screen);
        m->rotation = 0;
        m->is_primary = 1;
        c->monitor_count = 1;
    } else {
        int has_primary = 0;
        for (int i = 0; i < c->monitor_count; i++) {
            if (c->monitors[i].is_primary) { has_primary = 1; break; }
        }
        if (!has_primary) c->monitors[0].is_primary = 1;
    }
}

void* ND_X11CapCreate(void) {
    X11CapCtx* c = (X11CapCtx*)calloc(1, sizeof(X11CapCtx));
    if (!c) return NULL;
    c->shminfo.shmid = -1;
    if (!load_x11_syms(c)) {
        ND_X11CapDestroy(c);
        return NULL;
    }
    if (c->pXInitThreads) c->pXInitThreads();
    Display* dpy = c->pXOpenDisplay(NULL);
    if (!dpy) {
        ND_X11CapDestroy(c);
        return NULL;
    }
    c->dpy = dpy;
    c->screen = c->pXDefaultScreen(dpy);
    c->root = c->pXRootWindow(dpy, c->screen);
    c->use_shm = (c->pXShmQueryExtension && c->pXShmQueryExtension(dpy)) ? 1 : 0;
    refresh_monitors(c);
    return c;
}

void ND_X11CapDestroy(void* ctx) {
    X11CapCtx* c = (X11CapCtx*)ctx;
    if (!c) return;
    release_shm(c);
    if (c->dpy && c->pXCloseDisplay) c->pXCloseDisplay(c->dpy);
    if (c->libXrandr) dlclose(c->libXrandr);
    if (c->libXext) dlclose(c->libXext);
    if (c->libX11) dlclose(c->libX11);
    free(c);
}

int ND_X11CapIsShm(void* ctx) {
    X11CapCtx* c = (X11CapCtx*)ctx;
    return c ? c->use_shm : 0;
}

int ND_X11CapGetMonitors(void* ctx, NDX11Monitor* out, int max_count) {
    X11CapCtx* c = (X11CapCtx*)ctx;
    if (!c || !out || max_count <= 0) return 0;
    int n = c->monitor_count < max_count ? c->monitor_count : max_count;
    memcpy(out, c->monitors, (size_t)n * sizeof(NDX11Monitor));
    return n;
}

int ND_X11CapCaptureFrame(void* ctx, int monitor_idx, uint8_t* out_bgra, int max_bytes, int* out_w, int* out_h) {
    X11CapCtx* c = (X11CapCtx*)ctx;
    if (!c || !out_bgra || monitor_idx < 0 || monitor_idx >= c->monitor_count) return -1;
    NDX11Monitor m = c->monitors[monitor_idx];
    int need = m.width * m.height * 4;
    if (max_bytes < need) return -2;

    XImage* img = NULL;
    int destroy_img = 0;

    if (ensure_shm(c, m.width, m.height)) {
        x11_error_flag = 0;
        int (*old_handler)(Display*, XErrorEvent*) = c->pXSetErrorHandler(x11_err_handler);
        Status ok = c->pXShmGetImage(c->dpy, c->root, c->shm_img, m.x, m.y, AllPlanes);
        c->pXSync(c->dpy, False);
        c->pXSetErrorHandler(old_handler);
        if (ok && !x11_error_flag) {
            img = c->shm_img;
        }
    }
    if (!img) {
        x11_error_flag = 0;
        int (*old_handler)(Display*, XErrorEvent*) = c->pXSetErrorHandler(x11_err_handler);
        img = c->pXGetImage(c->dpy, c->root, m.x, m.y, (unsigned int)m.width, (unsigned int)m.height, AllPlanes, ZPixmap);
        c->pXSync(c->dpy, False);
        c->pXSetErrorHandler(old_handler);
        if (!img || x11_error_flag) {
            if (img) img->f.destroy_image(img);
            return -3;
        }
        destroy_img = 1;
    }

    if (img->bits_per_pixel != 32) {
        if (destroy_img) img->f.destroy_image(img);
        return -4;
    }

    int row_bytes = m.width * 4;
    for (int y = 0; y < m.height; y++) {
        const uint8_t* src = (const uint8_t*)img->data + (size_t)y * (size_t)img->bytes_per_line;
        uint8_t* dst = out_bgra + (size_t)y * (size_t)row_bytes;
        memcpy(dst, src, (size_t)row_bytes);
    }

    if (destroy_img) img->f.destroy_image(img);
    if (out_w) *out_w = m.width;
    if (out_h) *out_h = m.height;
    return need;
}
