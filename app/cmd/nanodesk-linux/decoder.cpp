//go:build linux && !android && cgo

#include "decoder.h"
#include <wels/codec_api.h>
#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

namespace {

typedef long (*WelsCreateDecoderFn)(ISVCDecoder**);
typedef void (*WelsDestroyDecoderFn)(ISVCDecoder*);

struct LinuxDecCtx {
    void* so = nullptr;
    WelsDestroyDecoderFn destroyFn = nullptr;
    ISVCDecoder* dec = nullptr;
};

static void* open_openh264(char* err_buf, int err_cap) {
    const char* envPath = getenv("NANODESK_OPENH264_LIB");
    const char* candidates[] = {
        envPath,
        "libopenh264.so.7",
        "libopenh264.so.8",
        "libopenh264.so.6",
        "libopenh264.so",
        "/usr/local/lib/libopenh264.so",
        "/usr/lib/x86_64-linux-gnu/libopenh264.so.7",
    };
    for (size_t i = 0; i < sizeof(candidates) / sizeof(candidates[0]); i++) {
        if (!candidates[i] || candidates[i][0] == '\0') continue;
        void* h = dlopen(candidates[i], RTLD_NOW | RTLD_LOCAL);
        if (h) return h;
    }
    if (err_buf && err_cap > 0) {
        snprintf(err_buf, (size_t)err_cap, "找不到 libopenh264.so");
    }
    return nullptr;
}

} // namespace

void* ND_LinuxDecCreate(char* err_buf, int err_cap) {
    void* so = open_openh264(err_buf, err_cap);
    if (!so) return nullptr;

    auto createFn = (WelsCreateDecoderFn)dlsym(so, "WelsCreateDecoder");
    auto destroyFn = (WelsDestroyDecoderFn)dlsym(so, "WelsDestroyDecoder");
    if (!createFn || !destroyFn) {
        if (err_buf && err_cap > 0) snprintf(err_buf, (size_t)err_cap, "libopenh264.so 缺少 WelsCreateDecoder");
        dlclose(so);
        return nullptr;
    }

    ISVCDecoder* dec = nullptr;
    if (createFn(&dec) != 0 || !dec) {
        if (err_buf && err_cap > 0) snprintf(err_buf, (size_t)err_cap, "WelsCreateDecoder 失敗");
        dlclose(so);
        return nullptr;
    }

    SDecodingParam param;
    memset(&param, 0, sizeof(param));
    param.sVideoProperty.eVideoBsType = VIDEO_BITSTREAM_AVC;
    if (dec->Initialize(&param) != cmResultSuccess) {
        if (err_buf && err_cap > 0) snprintf(err_buf, (size_t)err_cap, "OpenH264 解碼器初始化失敗");
        destroyFn(dec);
        dlclose(so);
        return nullptr;
    }

    auto* ctx = new LinuxDecCtx();
    ctx->so = so;
    ctx->destroyFn = destroyFn;
    ctx->dec = dec;
    return ctx;
}

void ND_LinuxDecDestroy(void* handle) {
    auto* ctx = (LinuxDecCtx*)handle;
    if (!ctx) return;
    if (ctx->dec && ctx->destroyFn) {
        ctx->dec->Uninitialize();
        ctx->destroyFn(ctx->dec);
    }
    if (ctx->so) dlclose(ctx->so);
    delete ctx;
}

int ND_LinuxDecDecode(void* handle, const uint8_t* annexb, int len, NDDecodedI420* out) {
    auto* ctx = (LinuxDecCtx*)handle;
    if (!ctx || !ctx->dec || !annexb || len <= 0 || !out) return -1;

    uint8_t* dst[3] = {nullptr, nullptr, nullptr};
    SBufferInfo info;
    memset(&info, 0, sizeof(info));

    DECODING_STATE st = ctx->dec->DecodeFrameNoDelay(annexb, len, dst, &info);
    if (info.iBufferStatus == 1 && dst[0] && dst[1] && dst[2]) {
        out->width = info.UsrData.sSystemBuffer.iWidth;
        out->height = info.UsrData.sSystemBuffer.iHeight;
        out->y_stride = info.UsrData.sSystemBuffer.iStride[0];
        out->uv_stride = info.UsrData.sSystemBuffer.iStride[1];
        out->y = dst[0];
        out->u = dst[1];
        out->v = dst[2];
        return 1;
    }
    if (st != dsErrorFree) {
        return -2;
    }
    return 0;
}
