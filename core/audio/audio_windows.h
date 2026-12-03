#pragma once
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

void *ND_AudioCapCreate(void);
int ND_AudioCapRead(void *ctx, int16_t *outStereo24k, int maxFrames);
void ND_AudioCapClose(void *ctx);

void *ND_AudioPlayCreate(void);
int ND_AudioPlayWrite(void *ctx, const int16_t *inStereo24k, int frames);
void ND_AudioPlayClose(void *ctx);

#ifdef __cplusplus
}
#endif
