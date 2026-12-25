#ifndef NANODESK_X11_CAPTURE_H
#define NANODESK_X11_CAPTURE_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    int index;
    char device[64];
    int x;
    int y;
    int width;
    int height;
    int rotation;
    int is_primary;
} NDX11Monitor;

void* ND_X11CapCreate(void);
void ND_X11CapDestroy(void* ctx);
int ND_X11CapIsShm(void* ctx);
int ND_X11CapGetMonitors(void* ctx, NDX11Monitor* out, int max_count);
int ND_X11CapCaptureFrame(void* ctx, int monitor_idx, uint8_t* out_bgra, int max_bytes, int* out_w, int* out_h);

#ifdef __cplusplus
}
#endif

#endif
