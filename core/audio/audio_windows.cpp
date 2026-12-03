#include "audio_windows.h"
#include <windows.h>
#include <mmdeviceapi.h>
#include <audioclient.h>
#include <mmreg.h>
#include <algorithm>
#include <cmath>
#include <cstring>
#include <new>
#include <vector>

static const CLSID CLSID_ND_MMDeviceEnumerator = {0xbcde0395, 0xe52f, 0x467c, {0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}};
static const IID IID_ND_IMMDeviceEnumerator    = {0xa95664d2, 0x9614, 0x4f35, {0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}};
static const IID IID_ND_IAudioClient           = {0x1cb9ad4c, 0xdbfa, 0x4c32, {0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}};
static const IID IID_ND_IAudioCaptureClient    = {0xc8adbd64, 0xe71e, 0x48a0, {0xa4, 0xde, 0x18, 0x5c, 0x39, 0x5c, 0xd3, 0x17}};
static const IID IID_ND_IAudioRenderClient     = {0xf294acfc, 0x3146, 0x4483, {0xa7, 0xbf, 0xad, 0xdc, 0xa7, 0xc2, 0x60, 0xe2}};
static const GUID SUBTYPE_ND_IEEE_FLOAT        = {0x00000003, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}};
static const GUID SUBTYPE_ND_PCM               = {0x00000001, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}};

static bool isFloatFormat(const WAVEFORMATEX *wf) {
    if (!wf) return false;
    if (wf->wFormatTag == WAVE_FORMAT_IEEE_FLOAT) return true;
    if (wf->wFormatTag == WAVE_FORMAT_EXTENSIBLE && wf->cbSize >= 22) {
        const auto *ext = reinterpret_cast<const WAVEFORMATEXTENSIBLE *>(wf);
        return memcmp(&ext->SubFormat, &SUBTYPE_ND_IEEE_FLOAT, sizeof(GUID)) == 0;
    }
    return false;
}

static bool isPCM16Format(const WAVEFORMATEX *wf) {
    if (!wf || wf->wBitsPerSample != 16) return false;
    if (wf->wFormatTag == WAVE_FORMAT_PCM) return true;
    if (wf->wFormatTag == WAVE_FORMAT_EXTENSIBLE && wf->cbSize >= 22) {
        const auto *ext = reinterpret_cast<const WAVEFORMATEXTENSIBLE *>(wf);
        return memcmp(&ext->SubFormat, &SUBTYPE_ND_PCM, sizeof(GUID)) == 0;
    }
    return false;
}

static int16_t floatToInt16(float v) {
    if (v > 1.0f) v = 1.0f;
    if (v < -1.0f) v = -1.0f;
    return static_cast<int16_t>(v * 32767.0f);
}

struct AudioCapCtx {
    IMMDeviceEnumerator *enumerator = nullptr;
    IMMDevice *device = nullptr;
    IAudioClient *client = nullptr;
    IAudioCaptureClient *capture = nullptr;
    WAVEFORMATEX *mixFmt = nullptr;
    bool comOwned = false;
    bool isFloat = false;
    bool isPCM16 = false;
    uint32_t srcRate = 48000;
    uint16_t srcChannels = 2;
    double resamplePos = 0.0;
    std::vector<int16_t> srcStereo; // L,R 交錯原始取樣率
    std::vector<int16_t> out24k;    // L,R 交錯 24kHz
};

extern "C" void ND_AudioCapClose(void *ptr) {
    auto *c = static_cast<AudioCapCtx *>(ptr);
    if (!c) return;
    if (c->client) c->client->Stop();
    if (c->capture) c->capture->Release();
    if (c->client) c->client->Release();
    if (c->device) c->device->Release();
    if (c->enumerator) c->enumerator->Release();
    if (c->mixFmt) CoTaskMemFree(c->mixFmt);
    if (c->comOwned) CoUninitialize();
    delete c;
}

extern "C" void *ND_AudioCapCreate(void) {
    auto *c = new (std::nothrow) AudioCapCtx();
    if (!c) return nullptr;

    HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    if (SUCCEEDED(hr)) {
        c->comOwned = true;
    } else if (hr != RPC_E_CHANGED_MODE) {
        delete c;
        return nullptr;
    }

    if (FAILED(CoCreateInstance(CLSID_ND_MMDeviceEnumerator, nullptr, CLSCTX_ALL, IID_ND_IMMDeviceEnumerator, reinterpret_cast<void **>(&c->enumerator)))) {
        ND_AudioCapClose(c);
        return nullptr;
    }
    if (FAILED(c->enumerator->GetDefaultAudioEndpoint(eRender, eConsole, &c->device))) {
        ND_AudioCapClose(c);
        return nullptr;
    }
    if (FAILED(c->device->Activate(IID_ND_IAudioClient, CLSCTX_ALL, nullptr, reinterpret_cast<void **>(&c->client)))) {
        ND_AudioCapClose(c);
        return nullptr;
    }
    if (FAILED(c->client->GetMixFormat(&c->mixFmt)) || !c->mixFmt) {
        ND_AudioCapClose(c);
        return nullptr;
    }
    c->isFloat = isFloatFormat(c->mixFmt) && c->mixFmt->wBitsPerSample == 32;
    c->isPCM16 = isPCM16Format(c->mixFmt);
    if (!c->isFloat && !c->isPCM16) {
        ND_AudioCapClose(c);
        return nullptr;
    }
    c->srcRate = c->mixFmt->nSamplesPerSec;
    c->srcChannels = c->mixFmt->nChannels;
    if (c->srcRate == 0 || c->srcChannels == 0) {
        ND_AudioCapClose(c);
        return nullptr;
    }

    REFERENCE_TIME hnsBuf = 1000000; // 100ms
    if (FAILED(c->client->Initialize(AUDCLNT_SHAREMODE_SHARED, AUDCLNT_STREAMFLAGS_LOOPBACK, hnsBuf, 0, c->mixFmt, nullptr))) {
        ND_AudioCapClose(c);
        return nullptr;
    }
    if (FAILED(c->client->GetService(IID_ND_IAudioCaptureClient, reinterpret_cast<void **>(&c->capture)))) {
        ND_AudioCapClose(c);
        return nullptr;
    }
    if (FAILED(c->client->Start())) {
        ND_AudioCapClose(c);
        return nullptr;
    }
    return c;
}

extern "C" int ND_AudioCapRead(void *ptr, int16_t *outStereo24k, int maxFrames) {
    auto *c = static_cast<AudioCapCtx *>(ptr);
    if (!c || !outStereo24k || maxFrames <= 0) return -1;

    UINT32 packetFrames = 0;
    HRESULT hr = c->capture->GetNextPacketSize(&packetFrames);
    if (FAILED(hr)) return -1;

    while (packetFrames > 0) {
        BYTE *data = nullptr;
        UINT32 numFrames = 0;
        DWORD flags = 0;
        hr = c->capture->GetBuffer(&data, &numFrames, &flags, nullptr, nullptr);
        if (FAILED(hr)) return -1;

        size_t oldSamples = c->srcStereo.size();
        c->srcStereo.resize(oldSamples + static_cast<size_t>(numFrames) * 2);
        int16_t *dst = c->srcStereo.data() + oldSamples;

        if ((flags & AUDCLNT_BUFFERFLAGS_SILENT) || !data) {
            std::memset(dst, 0, static_cast<size_t>(numFrames) * 2 * sizeof(int16_t));
        } else if (c->isFloat) {
            const float *src = reinterpret_cast<const float *>(data);
            for (UINT32 i = 0; i < numFrames; i++) {
                float l = src[i * c->srcChannels];
                float r = (c->srcChannels >= 2) ? src[i * c->srcChannels + 1] : l;
                dst[i * 2] = floatToInt16(l);
                dst[i * 2 + 1] = floatToInt16(r);
            }
        } else {
            const int16_t *src = reinterpret_cast<const int16_t *>(data);
            for (UINT32 i = 0; i < numFrames; i++) {
                int16_t l = src[i * c->srcChannels];
                int16_t r = (c->srcChannels >= 2) ? src[i * c->srcChannels + 1] : l;
                dst[i * 2] = l;
                dst[i * 2 + 1] = r;
            }
        }

        c->capture->ReleaseBuffer(numFrames);
        hr = c->capture->GetNextPacketSize(&packetFrames);
        if (FAILED(hr)) return -1;
    }

    // 線性重採樣至 24,000 Hz stereo。
    size_t availSrc = c->srcStereo.size() / 2;
    if (availSrc >= 2) {
        double step = static_cast<double>(c->srcRate) / 24000.0;
        while (c->resamplePos + 1.0 < static_cast<double>(availSrc)) {
            size_t idx = static_cast<size_t>(c->resamplePos);
            double frac = c->resamplePos - static_cast<double>(idx);
            double l = c->srcStereo[idx * 2] * (1.0 - frac) + c->srcStereo[(idx + 1) * 2] * frac;
            double r = c->srcStereo[idx * 2 + 1] * (1.0 - frac) + c->srcStereo[(idx + 1) * 2 + 1] * frac;
            c->out24k.push_back(static_cast<int16_t>(l));
            c->out24k.push_back(static_cast<int16_t>(r));
            c->resamplePos += step;
        }
        size_t consumed = static_cast<size_t>(c->resamplePos);
        if (consumed > 0 && consumed <= availSrc) {
            c->srcStereo.erase(c->srcStereo.begin(), c->srcStereo.begin() + consumed * 2);
            c->resamplePos -= static_cast<double>(consumed);
        }
    }

    int availOut = static_cast<int>(c->out24k.size() / 2);
    if (availOut < maxFrames) {
        return 0;
    }
    std::memcpy(outStereo24k, c->out24k.data(), static_cast<size_t>(maxFrames) * 2 * sizeof(int16_t));
    c->out24k.erase(c->out24k.begin(), c->out24k.begin() + static_cast<size_t>(maxFrames) * 2);
    // 防止極端情況下累積過多延遲。
    if (c->out24k.size() > 24000 * 2 / 5) {
        c->out24k.clear();
    }
    return maxFrames;
}

struct AudioPlayCtx {
    IMMDeviceEnumerator *enumerator = nullptr;
    IMMDevice *device = nullptr;
    IAudioClient *client = nullptr;
    IAudioRenderClient *render = nullptr;
    WAVEFORMATEX *mixFmt = nullptr;
    UINT32 bufferFrames = 0;
    bool comOwned = false;
    bool isFloat = false;
    bool isPCM16 = false;
    uint32_t dstRate = 48000;
    uint16_t dstChannels = 2;
};

extern "C" void ND_AudioPlayClose(void *ptr) {
    auto *p = static_cast<AudioPlayCtx *>(ptr);
    if (!p) return;
    if (p->client) p->client->Stop();
    if (p->render) p->render->Release();
    if (p->client) p->client->Release();
    if (p->device) p->device->Release();
    if (p->enumerator) p->enumerator->Release();
    if (p->mixFmt) CoTaskMemFree(p->mixFmt);
    if (p->comOwned) CoUninitialize();
    delete p;
}

extern "C" void *ND_AudioPlayCreate(void) {
    auto *p = new (std::nothrow) AudioPlayCtx();
    if (!p) return nullptr;

    HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    if (SUCCEEDED(hr)) {
        p->comOwned = true;
    } else if (hr != RPC_E_CHANGED_MODE) {
        delete p;
        return nullptr;
    }

    if (FAILED(CoCreateInstance(CLSID_ND_MMDeviceEnumerator, nullptr, CLSCTX_ALL, IID_ND_IMMDeviceEnumerator, reinterpret_cast<void **>(&p->enumerator)))) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    if (FAILED(p->enumerator->GetDefaultAudioEndpoint(eRender, eConsole, &p->device))) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    if (FAILED(p->device->Activate(IID_ND_IAudioClient, CLSCTX_ALL, nullptr, reinterpret_cast<void **>(&p->client)))) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    if (FAILED(p->client->GetMixFormat(&p->mixFmt)) || !p->mixFmt) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    p->isFloat = isFloatFormat(p->mixFmt) && p->mixFmt->wBitsPerSample == 32;
    p->isPCM16 = isPCM16Format(p->mixFmt);
    if (!p->isFloat && !p->isPCM16) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    p->dstRate = p->mixFmt->nSamplesPerSec;
    p->dstChannels = p->mixFmt->nChannels;
    if (p->dstRate == 0 || p->dstChannels == 0) {
        ND_AudioPlayClose(p);
        return nullptr;
    }

    REFERENCE_TIME hnsBuf = 1000000; // 100ms
    if (FAILED(p->client->Initialize(AUDCLNT_SHAREMODE_SHARED, 0, hnsBuf, 0, p->mixFmt, nullptr))) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    if (FAILED(p->client->GetBufferSize(&p->bufferFrames))) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    if (FAILED(p->client->GetService(IID_ND_IAudioRenderClient, reinterpret_cast<void **>(&p->render)))) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    if (FAILED(p->client->Start())) {
        ND_AudioPlayClose(p);
        return nullptr;
    }
    return p;
}

extern "C" int ND_AudioPlayWrite(void *ptr, const int16_t *inStereo24k, int frames) {
    auto *p = static_cast<AudioPlayCtx *>(ptr);
    if (!p || !inStereo24k || frames <= 0) return -1;

    UINT32 padding = 0;
    if (FAILED(p->client->GetCurrentPadding(&padding))) return -1;

    // 限制最大排隊延遲在 ~80ms 內，超過則略過該包以免延遲越積越長。
    UINT32 maxQueued = (p->dstRate * 80) / 1000;
    if (padding > maxQueued) {
        return 0;
    }

    UINT32 outFrames = static_cast<UINT32>((static_cast<uint64_t>(frames) * p->dstRate) / 24000);
    if (outFrames == 0) return 0;
    UINT32 avail = p->bufferFrames - padding;
    if (outFrames > avail) {
        outFrames = avail;
    }
    if (outFrames == 0) return 0;

    BYTE *buf = nullptr;
    if (FAILED(p->render->GetBuffer(outFrames, &buf)) || !buf) return -1;

    double step = static_cast<double>(frames) / static_cast<double>(outFrames);
    if (p->isFloat) {
        float *dst = reinterpret_cast<float *>(buf);
        for (UINT32 i = 0; i < outFrames; i++) {
            double pos = i * step;
            int idx = static_cast<int>(pos);
            int idx2 = std::min(idx + 1, frames - 1);
            double frac = pos - idx;
            float l = static_cast<float>((inStereo24k[idx * 2] * (1.0 - frac) + inStereo24k[idx2 * 2] * frac) / 32768.0);
            float r = static_cast<float>((inStereo24k[idx * 2 + 1] * (1.0 - frac) + inStereo24k[idx2 * 2 + 1] * frac) / 32768.0);
            dst[i * p->dstChannels] = l;
            if (p->dstChannels >= 2) {
                dst[i * p->dstChannels + 1] = r;
            }
            for (UINT16 ch = 2; ch < p->dstChannels; ch++) {
                dst[i * p->dstChannels + ch] = 0.0f;
            }
        }
    } else {
        int16_t *dst = reinterpret_cast<int16_t *>(buf);
        for (UINT32 i = 0; i < outFrames; i++) {
            double pos = i * step;
            int idx = static_cast<int>(pos);
            int idx2 = std::min(idx + 1, frames - 1);
            double frac = pos - idx;
            int16_t l = static_cast<int16_t>(inStereo24k[idx * 2] * (1.0 - frac) + inStereo24k[idx2 * 2] * frac);
            int16_t r = static_cast<int16_t>(inStereo24k[idx * 2 + 1] * (1.0 - frac) + inStereo24k[idx2 * 2 + 1] * frac);
            dst[i * p->dstChannels] = l;
            if (p->dstChannels >= 2) {
                dst[i * p->dstChannels + 1] = r;
            }
            for (UINT16 ch = 2; ch < p->dstChannels; ch++) {
                dst[i * p->dstChannels + ch] = 0;
            }
        }
    }

    if (FAILED(p->render->ReleaseBuffer(outFrames, 0))) return -1;
    return static_cast<int>(outFrames);
}
