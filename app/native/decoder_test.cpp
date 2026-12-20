#include <string>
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

extern "C" unsigned char* ND_DecoderPixels(void* p) {
    return static_cast<Decoder*>(p)->bgra.data();
}
extern "C" int ND_TestText(unsigned char* pixels, int width, int height) {
    BITMAPINFO bi = {};
    bi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
    bi.bmiHeader.biWidth = width;
    bi.bmiHeader.biHeight = -height;
    bi.bmiHeader.biPlanes = 1;
    bi.bmiHeader.biBitCount = 32;
    void* bits = nullptr;
    HDC dc = CreateCompatibleDC(nullptr);
    HBITMAP bitmap = CreateDIBSection(dc, &bi, DIB_RGB_COLORS, &bits, nullptr, 0);
    if (!bitmap) {DeleteDC(dc);return 0;}
    auto old = SelectObject(dc, bitmap);
    memset(bits, 255, width*height*4);
    auto font = CreateFontW(-14,0,0,0,FW_NORMAL,0,0,0,DEFAULT_CHARSET,0,0,CLEARTYPE_QUALITY,0,L"Microsoft JhengHei");
    auto previous = SelectObject(dc,font);
    for(int y=0;y<height;y+=21) {
        SetTextColor(dc, y%2 ? RGB(28,61,181) : RGB(35,35,35));
        for(int x=0;x<width;x+=320) {
            std::wstring line = std::to_wstring(y*width+x)+L"  未末 日目 土士 認證 0O1Il 文字測試";
            TextOutW(dc,x,y,line.data(),int(line.size()));
        }
    }
    GdiFlush();
    memcpy(pixels,bits,width*height*4);
    SelectObject(dc,previous);
    SelectObject(dc,old);
    DeleteObject(font);
    DeleteObject(bitmap);
    DeleteDC(dc);
    return 1;
}