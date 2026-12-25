#ifndef NANODESK_PULSE_LINUX_H
#define NANODESK_PULSE_LINUX_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

void* ND_PulseOpenCapture(int sample_rate, int channels, char* err_buf, int err_cap);
int ND_PulseRead(void* handle, int16_t* pcm, int frames);
void ND_PulseClose(void* handle);
void* ND_PulseOpenPlay(int sample_rate, int channels, char* err_buf, int err_cap);
int ND_PulseWrite(void* handle, const int16_t* pcm, int frames);

#ifdef __cplusplus
}
#endif

#endif
