//go:build linux && !android && cgo

#include "pulse_linux.h"
#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// PulseAudio Simple ABI constants (frozen across libpulse-simple.so.0)
#define PA_STREAM_PLAYBACK 1
#define PA_STREAM_RECORD   2
#define PA_SAMPLE_S16LE    3

typedef struct {
    int format;
    uint32_t rate;
    uint8_t channels;
} pa_sample_spec_compat;

typedef struct {
    uint32_t maxlength;
    uint32_t tlength;
    uint32_t prebuf;
    uint32_t minreq;
    uint32_t fragsize;
} pa_buffer_attr_compat;

typedef struct {
    void* lib;
    void* pa;
    int channels;
    void* (*p_new)(const char*, const char*, int, const char*, const char*, const pa_sample_spec_compat*, const void*, const pa_buffer_attr_compat*, int*);
    void (*p_free)(void*);
    int (*p_read)(void*, void*, size_t, int*);
    int (*p_write)(void*, const void*, size_t, int*);
    const char* (*p_strerror)(int);
} PulseCtx;

static PulseCtx* open_pulse(int dir, int sample_rate, int channels, const char* dev, char* err_buf, int err_cap) {
    PulseCtx* c = (PulseCtx*)calloc(1, sizeof(PulseCtx));
    if (!c) return NULL;
    c->channels = channels;
    c->lib = dlopen("libpulse-simple.so.0", RTLD_LAZY | RTLD_LOCAL);
    if (!c->lib) {
        if (err_buf && err_cap > 0) snprintf(err_buf, (size_t)err_cap, "找不到 libpulse-simple.so.0");
        free(c);
        return NULL;
    }
    c->p_new = (void* (*)(const char*, const char*, int, const char*, const char*, const pa_sample_spec_compat*, const void*, const pa_buffer_attr_compat*, int*))dlsym(c->lib, "pa_simple_new");
    c->p_free = (void (*)(void*))dlsym(c->lib, "pa_simple_free");
    c->p_read = (int (*)(void*, void*, size_t, int*))dlsym(c->lib, "pa_simple_read");
    c->p_write = (int (*)(void*, const void*, size_t, int*))dlsym(c->lib, "pa_simple_write");
    c->p_strerror = (const char* (*)(int))dlsym(c->lib, "pa_strerror");
    if (!c->p_new || !c->p_free || !c->p_read || !c->p_write) {
        if (err_buf && err_cap > 0) snprintf(err_buf, (size_t)err_cap, "libpulse-simple.so.0 符號不完整");
        dlclose(c->lib);
        free(c);
        return NULL;
    }

    pa_sample_spec_compat ss;
    ss.format = PA_SAMPLE_S16LE;
    ss.rate = (uint32_t)sample_rate;
    ss.channels = (uint8_t)channels;

    pa_buffer_attr_compat attr;
    memset(&attr, 0xFF, sizeof(attr)); // (uint32_t)-1 = default
    if (dir == PA_STREAM_RECORD) {
        attr.fragsize = (uint32_t)(sample_rate / 50) * (uint32_t)channels * 2; // 20ms
    } else {
        attr.tlength = (uint32_t)(sample_rate / 25) * (uint32_t)channels * 2;  // 40ms
        attr.minreq = (uint32_t)(sample_rate / 50) * (uint32_t)channels * 2;
    }

    int pa_err = 0;
    c->pa = c->p_new(NULL, "NanoDesk", dir, dev, dir == PA_STREAM_RECORD ? "desktop-audio" : "remote-audio", &ss, NULL, &attr, &pa_err);
    if (!c->pa) {
        if (err_buf && err_cap > 0) {
            const char* msg = c->p_strerror ? c->p_strerror(pa_err) : "pa_simple_new failed";
            snprintf(err_buf, (size_t)err_cap, "%s", msg ? msg : "pa_simple_new failed");
        }
        dlclose(c->lib);
        free(c);
        return NULL;
    }
    return c;
}

void* ND_PulseOpenCapture(int sample_rate, int channels, char* err_buf, int err_cap) {
    PulseCtx* c = open_pulse(PA_STREAM_RECORD, sample_rate, channels, "@DEFAULT_MONITOR@", err_buf, err_cap);
    if (!c) {
        c = open_pulse(PA_STREAM_RECORD, sample_rate, channels, NULL, err_buf, err_cap);
    }
    return c;
}

int ND_PulseRead(void* handle, int16_t* pcm, int frames) {
    PulseCtx* c = (PulseCtx*)handle;
    if (!c || !c->pa || !pcm || frames <= 0) return -1;
    int pa_err = 0;
    size_t bytes = (size_t)frames * (size_t)c->channels * sizeof(int16_t);
    if (c->p_read(c->pa, pcm, bytes, &pa_err) < 0) return -2;
    return frames;
}

void* ND_PulseOpenPlay(int sample_rate, int channels, char* err_buf, int err_cap) {
    return open_pulse(PA_STREAM_PLAYBACK, sample_rate, channels, NULL, err_buf, err_cap);
}

int ND_PulseWrite(void* handle, const int16_t* pcm, int frames) {
    PulseCtx* c = (PulseCtx*)handle;
    if (!c || !c->pa || !pcm || frames <= 0) return -1;
    int pa_err = 0;
    size_t bytes = (size_t)frames * (size_t)c->channels * sizeof(int16_t);
    if (c->p_write(c->pa, pcm, bytes, &pa_err) < 0) return -2;
    return 0;
}

void ND_PulseClose(void* handle) {
    PulseCtx* c = (PulseCtx*)handle;
    if (!c) return;
    if (c->pa && c->p_free) c->p_free(c->pa);
    if (c->lib) dlclose(c->lib);
    free(c);
}
