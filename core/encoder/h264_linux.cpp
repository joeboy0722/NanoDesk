//go:build linux && !android && cgo

#include "h264_linux.h"
#include <wels/codec_api.h>
#include <dlfcn.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <vector>

namespace {

typedef int (*WelsCreateSVCEncoderFn)(ISVCEncoder**);
typedef void (*WelsDestroySVCEncoderFn)(ISVCEncoder*);

struct LinuxH264Ctx {
    int width = 0;
    int height = 0;
    int fps = 30;
    long long frameIndex = 0;
    bool forceKey = true;
    void* so = nullptr;
    WelsDestroySVCEncoderFn destroyFn = nullptr;
    ISVCEncoder* enc = nullptr;
    std::vector<unsigned char> i420;
};

static inline unsigned char clamp_u8(int v) {
    if (v < 0) return 0;
    if (v > 255) return 255;
    return (unsigned char)v;
}

// Fast BT.601 BGRA -> I420 conversion
static void bgra_to_i420(const unsigned char* bgra, int w, int h, unsigned char* dst) {
    int ySize = w * h;
    int uvW = (w + 1) / 2;
    int uvH = (h + 1) / 2;
    unsigned char* yPlane = dst;
    unsigned char* uPlane = dst + ySize;
    unsigned char* vPlane = uPlane + uvW * uvH;

    for (int j = 0; j < h; j++) {
        const unsigned char* row = bgra + (size_t)j * (size_t)w * 4;
        unsigned char* yRow = yPlane + (size_t)j * (size_t)w;
        for (int i = 0; i < w; i++) {
            int b = row[i * 4 + 0];
            int g = row[i * 4 + 1];
            int r = row[i * 4 + 2];
            yRow[i] = clamp_u8(((66 * r + 129 * g + 25 * b + 128) >> 8) + 16);
        }
    }

    for (int j = 0; j < h; j += 2) {
        const unsigned char* row0 = bgra + (size_t)j * (size_t)w * 4;
        const unsigned char* row1 = (j + 1 < h) ? (bgra + (size_t)(j + 1) * (size_t)w * 4) : row0;
        unsigned char* uRow = uPlane + (size_t)(j / 2) * (size_t)uvW;
        unsigned char* vRow = vPlane + (size_t)(j / 2) * (size_t)uvW;
        for (int i = 0; i < w; i += 2) {
            int i1 = (i + 1 < w) ? (i + 1) : i;
            int b = (row0[i * 4 + 0] + row0[i1 * 4 + 0] + row1[i * 4 + 0] + row1[i1 * 4 + 0]) >> 2;
            int g = (row0[i * 4 + 1] + row0[i1 * 4 + 1] + row1[i * 4 + 1] + row1[i1 * 4 + 1]) >> 2;
            int r = (row0[i * 4 + 2] + row0[i1 * 4 + 2] + row1[i * 4 + 2] + row1[i1 * 4 + 2]) >> 2;
            uRow[i / 2] = clamp_u8(((-38 * r - 74 * g + 112 * b + 128) >> 8) + 128);
            vRow[i / 2] = clamp_u8(((112 * r - 94 * g - 18 * b + 128) >> 8) + 128);
        }
    }
}

static bool probe_vaapi_available() {
    void* va = dlopen("libva.so.2", RTLD_LAZY);
    if (!va) return false;
    dlclose(va);
    for (int i = 128; i <= 135; i++) {
        char dev[32];
        snprintf(dev, sizeof(dev), "/dev/dri/renderD%d", i);
        if (access(dev, R_OK | W_OK) == 0) {
            return true;
        }
    }
    return false;
}

static void* open_openh264(char* errBuf, int errBufLen) {
    const char* envPath = getenv("NANODESK_OPENH264_LIB");
    const char* candidates[] = {
        envPath,
        "libopenh264.so.7",
        "libopenh264.so.8",
        "libopenh264.so.6",
        "libopenh264.so",
        "/usr/local/lib/libopenh264.so",
        "/usr/lib/x86_64-linux-gnu/libopenh264.so.7",
        "/usr/lib/aarch64-linux-gnu/libopenh264.so.7",
    };
    for (size_t i = 0; i < sizeof(candidates) / sizeof(candidates[0]); i++) {
        if (!candidates[i] || candidates[i][0] == '\0') continue;
        void* h = dlopen(candidates[i], RTLD_NOW | RTLD_LOCAL);
        if (h) return h;
    }
    snprintf(errBuf, (size_t)errBufLen,
        "找不到 OpenH264 動態函式庫 (libopenh264.so)；請安裝系統套件或從 Cisco 官方下載後設定 NANODESK_OPENH264_LIB");
    return nullptr;
}

} // namespace

void* ND_LinuxH264Create(int width, int height, int fps, int bitrateKbps, char* backendBuf, int backendBufLen, char* errBuf, int errBufLen) {
    if (width <= 0 || height <= 0 || (width & 1) || (height & 1)) {
        snprintf(errBuf, (size_t)errBufLen, "H.264 編碼解析度必須為正偶數 (%dx%d)", width, height);
        return nullptr;
    }

    bool vaapiDetected = probe_vaapi_available();
    void* so = open_openh264(errBuf, errBufLen);
    if (!so) {
        return nullptr;
    }

    auto createFn = (WelsCreateSVCEncoderFn)dlsym(so, "WelsCreateSVCEncoder");
    auto destroyFn = (WelsDestroySVCEncoderFn)dlsym(so, "WelsDestroySVCEncoder");
    if (!createFn || !destroyFn) {
        snprintf(errBuf, (size_t)errBufLen, "libopenh264.so 缺少 WelsCreateSVCEncoder 符號");
        dlclose(so);
        return nullptr;
    }

    ISVCEncoder* enc = nullptr;
    if (createFn(&enc) != 0 || !enc) {
        snprintf(errBuf, (size_t)errBufLen, "WelsCreateSVCEncoder 建立失敗");
        dlclose(so);
        return nullptr;
    }

    SEncParamExt param;
    memset(&param, 0, sizeof(param));
    enc->GetDefaultParams(&param);
    param.iUsageType = SCREEN_CONTENT_REAL_TIME;
    param.iPicWidth = width;
    param.iPicHeight = height;
    param.iTargetBitrate = bitrateKbps * 1000;
    param.iMaxBitrate = bitrateKbps * 1500;
    param.iRCMode = RC_OFF_MODE;
    param.fMaxFrameRate = (float)fps;
    param.uiIntraPeriod = (unsigned int)(fps * 2);
    param.bEnableDenoise = 0;
    param.bEnableBackgroundDetection = 0;
    param.bEnableAdaptiveQuant = 0;
    param.bEnableFrameSkip = 0;
    param.bPrefixNalAddingCtrl = 0;
    param.iSpatialLayerNum = 1;
    param.sSpatialLayers[0].iVideoWidth = width;
    param.sSpatialLayers[0].iVideoHeight = height;
    param.sSpatialLayers[0].fFrameRate = (float)fps;
    param.sSpatialLayers[0].iSpatialBitrate = bitrateKbps * 1000;
    param.sSpatialLayers[0].iMaxSpatialBitrate = bitrateKbps * 1500;
    param.sSpatialLayers[0].iDLayerQp = (bitrateKbps <= 1500) ? 38 : ((bitrateKbps <= 3000) ? 32 : 26);
    param.sSpatialLayers[0].sSliceArgument.uiSliceMode = SM_SINGLE_SLICE;

    if (enc->InitializeExt(&param) != cmResultSuccess) {
        snprintf(errBuf, (size_t)errBufLen, "OpenH264 InitializeExt 失敗");
        destroyFn(enc);
        dlclose(so);
        return nullptr;
    }

    int videoFormat = videoFormatI420;
    enc->SetOption(ENCODER_OPTION_DATAFORMAT, &videoFormat);

    auto* ctx = new LinuxH264Ctx();
    ctx->width = width;
    ctx->height = height;
    ctx->fps = fps;
    ctx->so = so;
    ctx->destroyFn = destroyFn;
    ctx->enc = enc;
    ctx->i420.resize((size_t)width * (size_t)height * 3 / 2);

    if (backendBuf && backendBufLen > 0) {
        if (vaapiDetected) {
            snprintf(backendBuf, (size_t)backendBufLen, "OpenH264 (軟體備援；偵測到 VA-API 裝置但 PoC 採用 OpenH264)");
        } else {
            snprintf(backendBuf, (size_t)backendBufLen, "OpenH264 (軟體編碼；無可用 VA-API 硬體編碼)");
        }
    }
    return ctx;
}

int ND_LinuxH264Encode(void* handle, const unsigned char* bgraPixels, unsigned char* outNalu, int maxOutLen, int* isKeyframe) {
    auto* ctx = (LinuxH264Ctx*)handle;
    if (!ctx || !ctx->enc || !bgraPixels || !outNalu) return -1;

    bgra_to_i420(bgraPixels, ctx->width, ctx->height, ctx->i420.data());

    if (ctx->forceKey) {
        ctx->enc->ForceIntraFrame(true);
        ctx->forceKey = false;
    }

    SSourcePicture pic;
    memset(&pic, 0, sizeof(pic));
    pic.iColorFormat = videoFormatI420;
    pic.iPicWidth = ctx->width;
    pic.iPicHeight = ctx->height;
    pic.iStride[0] = ctx->width;
    pic.iStride[1] = ctx->width / 2;
    pic.iStride[2] = ctx->width / 2;
    pic.pData[0] = ctx->i420.data();
    pic.pData[1] = ctx->i420.data() + (size_t)ctx->width * (size_t)ctx->height;
    pic.pData[2] = pic.pData[1] + (size_t)(ctx->width / 2) * (size_t)(ctx->height / 2);
    pic.uiTimeStamp = (ctx->frameIndex * 1000LL) / (ctx->fps > 0 ? ctx->fps : 30);
    ctx->frameIndex++;

    SFrameBSInfo info;
    memset(&info, 0, sizeof(info));
    if (ctx->enc->EncodeFrame(&pic, &info) != cmResultSuccess) {
        return -2;
    }
    if (info.eFrameType == videoFrameTypeSkip || info.iLayerNum <= 0) {
        if (isKeyframe) *isKeyframe = 0;
        return 0;
    }

    int written = 0;
    for (int i = 0; i < info.iLayerNum; i++) {
        const SLayerBSInfo& layer = info.sLayerInfo[i];
        int layerSize = 0;
        for (int j = 0; j < layer.iNalCount; j++) {
            layerSize += layer.pNalLengthInByte[j];
        }
        if (written + layerSize > maxOutLen) {
            return -3;
        }
        memcpy(outNalu + written, layer.pBsBuf, (size_t)layerSize);
        written += layerSize;
    }
    if (isKeyframe) {
        *isKeyframe = (info.eFrameType == videoFrameTypeIDR || info.eFrameType == videoFrameTypeI) ? 1 : 0;
    }
    return written;
}

void ND_LinuxH264ForceKeyframe(void* handle) {
    auto* ctx = (LinuxH264Ctx*)handle;
    if (ctx) ctx->forceKey = true;
}

void ND_LinuxH264Destroy(void* handle) {
    auto* ctx = (LinuxH264Ctx*)handle;
    if (!ctx) return;
    if (ctx->enc && ctx->destroyFn) {
        ctx->destroyFn(ctx->enc);
    }
    if (ctx->so) {
        dlclose(ctx->so);
    }
    delete ctx;
}
