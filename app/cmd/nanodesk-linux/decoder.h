#ifndef NANODESK_LINUX_GUI_DECODER_H
#define NANODESK_LINUX_GUI_DECODER_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    int width;
    int height;
    int y_stride;
    int uv_stride;
    const uint8_t* y;
    const uint8_t* u;
    const uint8_t* v;
} NDDecodedI420;

void* ND_LinuxDecCreate(char* err_buf, int err_cap);
void ND_LinuxDecDestroy(void* handle);
int ND_LinuxDecDecode(void* handle, const uint8_t* annexb, int len, NDDecodedI420* out);

#ifdef __cplusplus
}
#endif

#endif
