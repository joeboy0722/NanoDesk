#ifndef NANODESK_XTEST_INPUT_H
#define NANODESK_XTEST_INPUT_H

#ifdef __cplusplus
extern "C" {
#endif

void* ND_XTestCreate(void);
void ND_XTestDestroy(void* ctx);
int ND_XTestMoveAbsolute(void* ctx, int x, int y);
int ND_XTestMouseButton(void* ctx, int button, int down);
int ND_XTestKeySym(void* ctx, unsigned long keysym, int down);
int ND_XTestTypeASCII(void* ctx, unsigned char ch);

#ifdef __cplusplus
}
#endif

#endif
