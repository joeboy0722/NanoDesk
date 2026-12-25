#ifndef NANODESK_H264_LINUX_H
#define NANODESK_H264_LINUX_H

#ifdef __cplusplus
extern "C" {
#endif

void* ND_LinuxH264Create(int width, int height, int fps, int bitrateKbps, char* backendBuf, int backendBufLen, char* errBuf, int errBufLen);
int ND_LinuxH264Encode(void* handle, const unsigned char* bgraPixels, unsigned char* outNalu, int maxOutLen, int* isKeyframe);
void ND_LinuxH264ForceKeyframe(void* handle);
void ND_LinuxH264Destroy(void* handle);

#ifdef __cplusplus
}
#endif

#endif
