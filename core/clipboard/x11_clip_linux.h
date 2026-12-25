#ifndef NANODESK_X11_CLIP_LINUX_H
#define NANODESK_X11_CLIP_LINUX_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

int ND_X11ClipInit(void);
void ND_X11ClipShutdown(void);
uint32_t ND_X11ClipSequence(void);
int ND_X11ClipSetText(const char* utf8, int len);
int ND_X11ClipSetPNG(const uint8_t* png, int len);
int ND_X11ClipSetFiles(const char* gnome_copied, int gnome_len, const char* uri_list, int uri_len);
int ND_X11ClipReadTarget(const char* target_name, uint8_t* out, int max_len);

#ifdef __cplusplus
}
#endif

#endif
