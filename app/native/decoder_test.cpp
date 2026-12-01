#include "decoder.h"
#include "native.h"
#include "decoder_input.h"
extern "C" int ND_TestDecoderBackpressure() {
    // Model an MFT that retains an earlier output and refuses this sample.
    int calls=0, drains=0, output=0;
    bool ready=false;
    HRESULT hr=submitDecoderInput([&]() -> HRESULT {
        ++calls;
        return ready ? S_OK : MF_E_NOTACCEPTING;
    }, [&] { ++drains; ready=true; return 1; }, output);
    if (hr!=S_OK || calls!=2 || drains!=1 || output!=1) return 1;
    calls=0; drains=0; output=0;
    hr=submitDecoderInput([&]() -> HRESULT {++calls;return MF_E_NOTACCEPTING;},
        [&] {++drains;return 0;},output);
    if (hr!=MF_E_NOTACCEPTING || calls!=2 || drains!=1) return 2;
    calls=0;
    hr=submitDecoderInput([&]() -> HRESULT {++calls;return MF_E_NOTACCEPTING;},
        [] {return -1;},output);
    if (SUCCEEDED(hr) || calls!=1) return 3;
    calls=0;drains=0;
    hr=submitDecoderInput([&]() -> HRESULT {++calls;return S_OK;},
        [&] {++drains;return 0;},output);
    return (hr==S_OK && calls==1 && drains==0) ? 0 : 4;
}
extern "C" void *ND_TestDecoderCreate() {
    CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
    if (FAILED(MFStartup(MF_VERSION)))
        return nullptr;
    return new Decoder(nullptr);
}
extern "C" int ND_TestDecoderFeed(void *p, const unsigned char *b, int n, int *w, int *h) {
    Decoder *d = (Decoder *)p;
    int result = d->feed(b, n);
    *w = int(d->width);
    *h = int(d->height);
    return result;
}
extern "C" void ND_TestDecoderClose(void *p) {
    delete (Decoder *)p;
    MFShutdown();
    CoUninitialize();
}

extern "C" void ND_TestDecoderTrace(void* p,unsigned long long frame){if(p)((Decoder*)p)->traceInputFrame=frame;}
extern "C" void ND_DecoderReset(void* p){if(p)((Decoder*)p)->reset();}
