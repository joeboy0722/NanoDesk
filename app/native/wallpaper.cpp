#include <windows.h>
#include <gdiplus.h>
#include <algorithm>
#include <memory>
#include <cstring>
#include "native.h"

extern "C" int ND_Wallpaper(unsigned char *pixels, int width, int height) {
    if (!pixels || width != 480 || height != 270) return 0;
    Gdiplus::GdiplusStartupInput input;
    ULONG_PTR token = 0;
    if (Gdiplus::GdiplusStartup(&token, &input, nullptr) != Gdiplus::Ok) return 0;
    struct Shutdown { ULONG_PTR token; ~Shutdown() { Gdiplus::GdiplusShutdown(token); } } shutdown{token};
    bool success = false;
    {
        Gdiplus::Bitmap thumbnail(width, height, PixelFormat32bppARGB);
        {
            Gdiplus::Graphics graphics(&thumbnail);
            COLORREF background = GetSysColor(COLOR_DESKTOP);
            graphics.Clear(Gdiplus::Color(255, GetRValue(background), GetGValue(background), GetBValue(background)));
            wchar_t path[32768] = {};
            if (SystemParametersInfoW(SPI_GETDESKWALLPAPER, 32768, path, 0) && path[0]) {
                Gdiplus::Bitmap image(path);
                if (image.GetLastStatus() != Gdiplus::Ok || !image.GetWidth() || !image.GetHeight()) {
                    return 0;
                }
                double scale = std::max(double(width) / image.GetWidth(), double(height) / image.GetHeight());
                int w = int(image.GetWidth() * scale + .5), h = int(image.GetHeight() * scale + .5);
                graphics.SetInterpolationMode(Gdiplus::InterpolationModeHighQualityBicubic);
                if (graphics.DrawImage(&image, (width-w)/2, (height-h)/2, w, h) != Gdiplus::Ok) return 0;
            }
        }
        Gdiplus::BitmapData data = {};
        Gdiplus::Rect bounds(0, 0, width, height);
        if (thumbnail.LockBits(&bounds, Gdiplus::ImageLockModeRead, PixelFormat32bppARGB, &data) == Gdiplus::Ok) {
            for (int y=0; y<height; ++y)
                memcpy(pixels + y*width*4, (unsigned char*)data.Scan0 + y*data.Stride, width*4);
            thumbnail.UnlockBits(&data);
            success = true;
        }
    }
    return success ? 1 : 0;
}
