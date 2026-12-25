//go:build linux && !android && cgo

#include "x11_clip_linux.h"
#include <X11/Xlib.h>
#include <X11/Xatom.h>
#include <dlfcn.h>
#include <pthread.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/select.h>
#include <unistd.h>

typedef struct {
    int type;
    unsigned long serial;
    Bool send_event;
    Display* display;
    Window window;
    int subtype;
    Window owner;
    Atom selection;
    Time timestamp;
    Time selection_timestamp;
} XFixesSelEvent;

static struct {
    void* libX11;
    void* libXfixes;
    Display* owner_dpy;
    Window owner_win;
    pthread_t thr;
    pthread_mutex_t mu;
    int running;
    int xfixes_ev_base;
    atomic_uint_least32_t seq;
    atomic_int own_next_notify;

    // Owned payload
    int kind; // 0=none, 1=text, 2=png, 3=files
    uint8_t* data1;
    int len1;
    uint8_t* data2;
    int len2;

    // Atoms
    Atom a_clipboard;
    Atom a_targets;
    Atom a_utf8;
    Atom a_text_plain;
    Atom a_png;
    Atom a_gnome_files;
    Atom a_uri_list;
    Atom a_incr;
    Atom a_prop;

    // X11 syms
    Status (*pXInitThreads)(void);
    Display* (*pXOpenDisplay)(const char*);
    int (*pXCloseDisplay)(Display*);
    int (*pXDefaultScreen)(Display*);
    Window (*pXRootWindow)(Display*, int);
    Window (*pXCreateSimpleWindow)(Display*, Window, int, int, unsigned int, unsigned int, unsigned int, unsigned long, unsigned long);
    int (*pXDestroyWindow)(Display*, Window);
    Atom (*pXInternAtom)(Display*, const char*, Bool);
    int (*pXSetSelectionOwner)(Display*, Atom, Window, Time);
    Window (*pXGetSelectionOwner)(Display*, Atom);
    int (*pXConvertSelection)(Display*, Atom, Atom, Atom, Window, Time);
    int (*pXChangeProperty)(Display*, Window, Atom, Atom, int, int, const unsigned char*, int);
    int (*pXGetWindowProperty)(Display*, Window, Atom, long, long, Bool, Atom, Atom*, int*, unsigned long*, unsigned long*, unsigned char**);
    int (*pXDeleteProperty)(Display*, Window, Atom);
    int (*pXFree)(void*);
    Status (*pXSendEvent)(Display*, Window, Bool, long, XEvent*);
    int (*pXNextEvent)(Display*, XEvent*);
    int (*pXPending)(Display*);
    int (*pXFlush)(Display*);
    int (*pXConnectionNumber)(Display*);
    Bool (*pXFixesQueryExtension)(Display*, int*, int*);
    void (*pXFixesSelectSelectionInput)(Display*, Window, Atom, unsigned long);
} xc;

static void free_payload_locked(void) {
    free(xc.data1); xc.data1 = NULL; xc.len1 = 0;
    free(xc.data2); xc.data2 = NULL; xc.len2 = 0;
    xc.kind = 0;
}

static void handle_selection_request(XSelectionRequestEvent* req) {
    XEvent resp;
    memset(&resp, 0, sizeof(resp));
    resp.xselection.type = SelectionNotify;
    resp.xselection.requestor = req->requestor;
    resp.xselection.selection = req->selection;
    resp.xselection.target = req->target;
    resp.xselection.time = req->time;
    resp.xselection.property = None;

    Atom prop = req->property != None ? req->property : req->target;
    pthread_mutex_lock(&xc.mu);
    if (req->target == xc.a_targets) {
        Atom targets[8];
        int n = 0;
        targets[n++] = xc.a_targets;
        if (xc.kind == 1) {
            targets[n++] = xc.a_utf8;
            targets[n++] = xc.a_text_plain;
            targets[n++] = XA_STRING;
        } else if (xc.kind == 2) {
            targets[n++] = xc.a_png;
        } else if (xc.kind == 3) {
            targets[n++] = xc.a_gnome_files;
            targets[n++] = xc.a_uri_list;
            targets[n++] = xc.a_utf8;
        }
        xc.pXChangeProperty(xc.owner_dpy, req->requestor, prop, XA_ATOM, 32, PropModeReplace, (const unsigned char*)targets, n);
        resp.xselection.property = prop;
    } else if (xc.kind == 1 && (req->target == xc.a_utf8 || req->target == xc.a_text_plain || req->target == XA_STRING) && xc.data1) {
        xc.pXChangeProperty(xc.owner_dpy, req->requestor, prop, req->target, 8, PropModeReplace, xc.data1, xc.len1);
        resp.xselection.property = prop;
    } else if (xc.kind == 2 && req->target == xc.a_png && xc.data1) {
        xc.pXChangeProperty(xc.owner_dpy, req->requestor, prop, xc.a_png, 8, PropModeReplace, xc.data1, xc.len1);
        resp.xselection.property = prop;
    } else if (xc.kind == 3) {
        if (req->target == xc.a_gnome_files && xc.data1) {
            xc.pXChangeProperty(xc.owner_dpy, req->requestor, prop, xc.a_gnome_files, 8, PropModeReplace, xc.data1, xc.len1);
            resp.xselection.property = prop;
        } else if ((req->target == xc.a_uri_list || req->target == xc.a_utf8) && xc.data2) {
            xc.pXChangeProperty(xc.owner_dpy, req->requestor, prop, req->target, 8, PropModeReplace, xc.data2, xc.len2);
            resp.xselection.property = prop;
        }
    }
    pthread_mutex_unlock(&xc.mu);

    xc.pXSendEvent(xc.owner_dpy, req->requestor, False, 0, &resp);
    xc.pXFlush(xc.owner_dpy);
}

static void* clip_loop(void* arg) {
    (void)arg;
    int fd = xc.pXConnectionNumber(xc.owner_dpy);
    while (xc.running) {
        while (xc.running && xc.pXPending(xc.owner_dpy) > 0) {
            XEvent ev;
            xc.pXNextEvent(xc.owner_dpy, &ev);
            if (ev.type == SelectionRequest) {
                handle_selection_request(&ev.xselectionrequest);
            } else if (ev.type == SelectionClear) {
                pthread_mutex_lock(&xc.mu);
                free_payload_locked();
                pthread_mutex_unlock(&xc.mu);
            } else if (xc.xfixes_ev_base > 0 && ev.type == xc.xfixes_ev_base) {
                XFixesSelEvent* xfe = (XFixesSelEvent*)&ev;
                if (xfe->selection == xc.a_clipboard) {
                    if (xfe->owner == xc.owner_win && atomic_exchange(&xc.own_next_notify, 0) == 1) {
                        // Own remote write; do not treat as local user copy
                    } else if (xfe->owner != xc.owner_win) {
                        atomic_fetch_add(&xc.seq, 1);
                    }
                }
            }
        }
        if (!xc.running) break;
        fd_set fds;
        FD_ZERO(&fds);
        FD_SET(fd, &fds);
        struct timeval tv = {0, 50000};
        select(fd + 1, &fds, NULL, NULL, &tv);
    }
    return NULL;
}

int ND_X11ClipInit(void) {
    if (xc.running) return 1;
    memset(&xc, 0, sizeof(xc));
    pthread_mutex_init(&xc.mu, NULL);
    atomic_store(&xc.seq, 1);

    xc.libX11 = dlopen("libX11.so.6", RTLD_LAZY | RTLD_LOCAL);
    if (!xc.libX11) return 0;

    xc.pXInitThreads = (Status (*)(void))dlsym(xc.libX11, "XInitThreads");
    xc.pXOpenDisplay = (Display* (*)(const char*))dlsym(xc.libX11, "XOpenDisplay");
    xc.pXCloseDisplay = (int (*)(Display*))dlsym(xc.libX11, "XCloseDisplay");
    xc.pXDefaultScreen = (int (*)(Display*))dlsym(xc.libX11, "XDefaultScreen");
    xc.pXRootWindow = (Window (*)(Display*, int))dlsym(xc.libX11, "XRootWindow");
    xc.pXCreateSimpleWindow = (Window (*)(Display*, Window, int, int, unsigned int, unsigned int, unsigned int, unsigned long, unsigned long))dlsym(xc.libX11, "XCreateSimpleWindow");
    xc.pXDestroyWindow = (int (*)(Display*, Window))dlsym(xc.libX11, "XDestroyWindow");
    xc.pXInternAtom = (Atom (*)(Display*, const char*, Bool))dlsym(xc.libX11, "XInternAtom");
    xc.pXSetSelectionOwner = (int (*)(Display*, Atom, Window, Time))dlsym(xc.libX11, "XSetSelectionOwner");
    xc.pXGetSelectionOwner = (Window (*)(Display*, Atom))dlsym(xc.libX11, "XGetSelectionOwner");
    xc.pXConvertSelection = (int (*)(Display*, Atom, Atom, Atom, Window, Time))dlsym(xc.libX11, "XConvertSelection");
    xc.pXChangeProperty = (int (*)(Display*, Window, Atom, Atom, int, int, const unsigned char*, int))dlsym(xc.libX11, "XChangeProperty");
    xc.pXGetWindowProperty = (int (*)(Display*, Window, Atom, long, long, Bool, Atom, Atom*, int*, unsigned long*, unsigned long*, unsigned char**))dlsym(xc.libX11, "XGetWindowProperty");
    xc.pXDeleteProperty = (int (*)(Display*, Window, Atom))dlsym(xc.libX11, "XDeleteProperty");
    xc.pXFree = (int (*)(void*))dlsym(xc.libX11, "XFree");
    xc.pXSendEvent = (Status (*)(Display*, Window, Bool, long, XEvent*))dlsym(xc.libX11, "XSendEvent");
    xc.pXNextEvent = (int (*)(Display*, XEvent*))dlsym(xc.libX11, "XNextEvent");
    xc.pXPending = (int (*)(Display*))dlsym(xc.libX11, "XPending");
    xc.pXFlush = (int (*)(Display*))dlsym(xc.libX11, "XFlush");
    xc.pXConnectionNumber = (int (*)(Display*))dlsym(xc.libX11, "XConnectionNumber");

    if (!xc.pXOpenDisplay || !xc.pXSetSelectionOwner || !xc.pXConvertSelection || !xc.pXGetWindowProperty) {
        dlclose(xc.libX11); xc.libX11 = NULL;
        return 0;
    }
    if (xc.pXInitThreads) xc.pXInitThreads();

    xc.owner_dpy = xc.pXOpenDisplay(NULL);
    if (!xc.owner_dpy) {
        dlclose(xc.libX11); xc.libX11 = NULL;
        return 0;
    }
    int scr = xc.pXDefaultScreen(xc.owner_dpy);
    Window root = xc.pXRootWindow(xc.owner_dpy, scr);
    xc.owner_win = xc.pXCreateSimpleWindow(xc.owner_dpy, root, -10, -10, 1, 1, 0, 0, 0);

    xc.a_clipboard = xc.pXInternAtom(xc.owner_dpy, "CLIPBOARD", False);
    xc.a_targets = xc.pXInternAtom(xc.owner_dpy, "TARGETS", False);
    xc.a_utf8 = xc.pXInternAtom(xc.owner_dpy, "UTF8_STRING", False);
    xc.a_text_plain = xc.pXInternAtom(xc.owner_dpy, "text/plain;charset=utf-8", False);
    xc.a_png = xc.pXInternAtom(xc.owner_dpy, "image/png", False);
    xc.a_gnome_files = xc.pXInternAtom(xc.owner_dpy, "x-special/gnome-copied-files", False);
    xc.a_uri_list = xc.pXInternAtom(xc.owner_dpy, "text/uri-list", False);
    xc.a_incr = xc.pXInternAtom(xc.owner_dpy, "INCR", False);
    xc.a_prop = xc.pXInternAtom(xc.owner_dpy, "NANODESK_CLIP_PROP", False);

    xc.libXfixes = dlopen("libXfixes.so.3", RTLD_LAZY | RTLD_LOCAL);
    if (xc.libXfixes) {
        xc.pXFixesQueryExtension = (Bool (*)(Display*, int*, int*))dlsym(xc.libXfixes, "XFixesQueryExtension");
        xc.pXFixesSelectSelectionInput = (void (*)(Display*, Window, Atom, unsigned long))dlsym(xc.libXfixes, "XFixesSelectSelectionInput");
        int ev = 0, err = 0;
        if (xc.pXFixesQueryExtension && xc.pXFixesSelectSelectionInput && xc.pXFixesQueryExtension(xc.owner_dpy, &ev, &err)) {
            xc.xfixes_ev_base = ev;
            // XFixesSetSelectionOwnerNotifyMask = 1
            xc.pXFixesSelectSelectionInput(xc.owner_dpy, root, xc.a_clipboard, 1L);
        }
    }

    xc.running = 1;
    pthread_create(&xc.thr, NULL, clip_loop, NULL);
    return 1;
}

void ND_X11ClipShutdown(void) {
    if (!xc.running) return;
    xc.running = 0;
    pthread_join(xc.thr, NULL);
    pthread_mutex_lock(&xc.mu);
    free_payload_locked();
    pthread_mutex_unlock(&xc.mu);
    if (xc.owner_dpy) {
        if (xc.owner_win) xc.pXDestroyWindow(xc.owner_dpy, xc.owner_win);
        xc.pXCloseDisplay(xc.owner_dpy);
        xc.owner_dpy = NULL;
    }
    if (xc.libXfixes) { dlclose(xc.libXfixes); xc.libXfixes = NULL; }
    if (xc.libX11) { dlclose(xc.libX11); xc.libX11 = NULL; }
    pthread_mutex_destroy(&xc.mu);
}

uint32_t ND_X11ClipSequence(void) {
    return (uint32_t)atomic_load(&xc.seq);
}

static int set_owned(int kind, const uint8_t* d1, int l1, const uint8_t* d2, int l2) {
    if (!xc.running || !xc.owner_dpy) return -1;
    pthread_mutex_lock(&xc.mu);
    free_payload_locked();
    if (d1 && l1 > 0) {
        xc.data1 = (uint8_t*)malloc((size_t)l1);
        if (xc.data1) { memcpy(xc.data1, d1, (size_t)l1); xc.len1 = l1; }
    }
    if (d2 && l2 > 0) {
        xc.data2 = (uint8_t*)malloc((size_t)l2);
        if (xc.data2) { memcpy(xc.data2, d2, (size_t)l2); xc.len2 = l2; }
    }
    xc.kind = kind;
    atomic_store(&xc.own_next_notify, 1);
    xc.pXSetSelectionOwner(xc.owner_dpy, xc.a_clipboard, xc.owner_win, CurrentTime);
    xc.pXFlush(xc.owner_dpy);
    pthread_mutex_unlock(&xc.mu);
    return (int)atomic_fetch_add(&xc.seq, 1) + 1;
}

int ND_X11ClipSetText(const char* utf8, int len) {
    return set_owned(1, (const uint8_t*)utf8, len, NULL, 0);
}

int ND_X11ClipSetPNG(const uint8_t* png, int len) {
    return set_owned(2, png, len, NULL, 0);
}

int ND_X11ClipSetFiles(const char* gnome_copied, int gnome_len, const char* uri_list, int uri_len) {
    return set_owned(3, (const uint8_t*)gnome_copied, gnome_len, (const uint8_t*)uri_list, uri_len);
}

int ND_X11ClipReadTarget(const char* target_name, uint8_t* out, int max_len) {
    if (!xc.running || !target_name || !out || max_len <= 0) return -1;

    // Fast path: if we own the selection, return directly from memory
    pthread_mutex_lock(&xc.mu);
    if (xc.kind == 1 && (strcmp(target_name, "UTF8_STRING") == 0 || strcmp(target_name, "text/plain;charset=utf-8") == 0)) {
        int n = xc.len1 < max_len ? xc.len1 : max_len;
        if (xc.data1 && n > 0) memcpy(out, xc.data1, (size_t)n);
        pthread_mutex_unlock(&xc.mu);
        return n;
    }
    if (xc.kind == 2 && strcmp(target_name, "image/png") == 0) {
        int n = xc.len1 < max_len ? xc.len1 : max_len;
        if (xc.data1 && n > 0) memcpy(out, xc.data1, (size_t)n);
        pthread_mutex_unlock(&xc.mu);
        return n;
    }
    if (xc.kind == 3 && strcmp(target_name, "x-special/gnome-copied-files") == 0) {
        int n = xc.len1 < max_len ? xc.len1 : max_len;
        if (xc.data1 && n > 0) memcpy(out, xc.data1, (size_t)n);
        pthread_mutex_unlock(&xc.mu);
        return n;
    }
    if (xc.kind == 3 && strcmp(target_name, "text/uri-list") == 0) {
        int n = xc.len2 < max_len ? xc.len2 : max_len;
        if (xc.data2 && n > 0) memcpy(out, xc.data2, (size_t)n);
        pthread_mutex_unlock(&xc.mu);
        return n;
    }
    pthread_mutex_unlock(&xc.mu);

    Display* dpy = xc.pXOpenDisplay(NULL);
    if (!dpy) return -2;
    Atom a_clip = xc.pXInternAtom(dpy, "CLIPBOARD", False);
    Window owner = xc.pXGetSelectionOwner(dpy, a_clip);
    if (owner == None || owner == xc.owner_win) {
        xc.pXCloseDisplay(dpy);
        return 0;
    }

    int scr = xc.pXDefaultScreen(dpy);
    Window root = xc.pXRootWindow(dpy, scr);
    Window win = xc.pXCreateSimpleWindow(dpy, root, -10, -10, 1, 1, 0, 0, 0);
    Atom a_tgt = xc.pXInternAtom(dpy, target_name, False);
    Atom a_prop = xc.pXInternAtom(dpy, "NANODESK_READ_PROP", False);
    Atom a_incr = xc.pXInternAtom(dpy, "INCR", False);

    xc.pXConvertSelection(dpy, a_clip, a_tgt, a_prop, win, CurrentTime);
    xc.pXFlush(dpy);

    int fd = xc.pXConnectionNumber(dpy);
    int got = 0;
    for (int iter = 0; iter < 20; iter++) {
        if (xc.pXPending(dpy) == 0) {
            fd_set fds;
            FD_ZERO(&fds);
            FD_SET(fd, &fds);
            struct timeval tv = {0, 50000};
            if (select(fd + 1, &fds, NULL, NULL, &tv) <= 0) continue;
        }
        XEvent ev;
        xc.pXNextEvent(dpy, &ev);
        if (ev.type == SelectionNotify) {
            if (ev.xselection.property != None) {
                Atom actual_type = None;
                int actual_fmt = 0;
                unsigned long nitems = 0, bytes_after = 0;
                unsigned char* prop_data = NULL;
                if (xc.pXGetWindowProperty(dpy, win, a_prop, 0, (long)((max_len + 3) / 4), True, AnyPropertyType,
                                           &actual_type, &actual_fmt, &nitems, &bytes_after, &prop_data) == Success && prop_data) {
                    if (actual_type != a_incr) {
                        int bytes = (int)nitems * (actual_fmt / 8);
                        if (bytes > max_len) bytes = max_len;
                        if (bytes > 0) memcpy(out, prop_data, (size_t)bytes);
                        got = bytes;
                    }
                    xc.pXFree(prop_data);
                }
            }
            break;
        }
    }

    xc.pXDestroyWindow(dpy, win);
    xc.pXCloseDisplay(dpy);
    return got;
}
