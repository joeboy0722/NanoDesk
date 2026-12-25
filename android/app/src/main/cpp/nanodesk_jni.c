#include <jni.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <android/log.h>
#include "libnanodesk_core.h"

#define LOG_TAG "NanoDeskJNI"
#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__)

static JavaVM* g_vm = NULL;
static jobject g_callback_obj = NULL;
static jmethodID g_on_event = NULL;
static jmethodID g_on_keyframe = NULL;
static jmethodID g_on_video = NULL;
static jmethodID g_on_control = NULL;
static jmethodID g_on_input = NULL;
static jmethodID g_on_audio = NULL;
static jmethodID g_on_snapshot = NULL;
static jmethodID g_on_clip_read = NULL;
static jmethodID g_on_clip_write = NULL;

// 取得目前執行緒的 JNIEnv，若由 Go 背景執行緒呼叫則暫時 Attach 並於結束時 Detach
static JNIEnv* acquire_env(jboolean* did_attach) {
    *did_attach = JNI_FALSE;
    if (!g_vm) return NULL;
    JNIEnv* env = NULL;
    jint res = (*g_vm)->GetEnv(g_vm, (void**)&env, JNI_VERSION_1_6);
    if (res == JNI_EDETACHED) {
        if ((*g_vm)->AttachCurrentThread(g_vm, &env, NULL) == JNI_OK) {
            *did_attach = JNI_TRUE;
        } else {
            return NULL;
        }
    } else if (res != JNI_OK) {
        return NULL;
    }
    return env;
}

static void release_env(jboolean did_attach) {
    if (did_attach && g_vm) {
        (*g_vm)->DetachCurrentThread(g_vm);
    }
}

static void c_on_event(const char* kind, const char* session, const char* text) {
    if (!g_callback_obj || !g_on_event) return;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) return;

    jstring jKind = (*env)->NewStringUTF(env, kind ? kind : "");
    jstring jSess = (*env)->NewStringUTF(env, session ? session : "");
    jstring jText = (*env)->NewStringUTF(env, text ? text : "");
    (*env)->CallVoidMethod(env, g_callback_obj, g_on_event, jKind, jSess, jText);
    (*env)->DeleteLocalRef(env, jKind);
    (*env)->DeleteLocalRef(env, jSess);
    (*env)->DeleteLocalRef(env, jText);

    release_env(attached);
}

static void c_on_video(const char* sid, const uint8_t* data, int len) {
    if (!g_callback_obj || !g_on_video || !data || len <= 0) return;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) return;

    jstring jSid = (*env)->NewStringUTF(env, sid ? sid : "");
    jbyteArray jData = (*env)->NewByteArray(env, len);
    if (jData) {
        (*env)->SetByteArrayRegion(env, jData, 0, len, (const jbyte*)data);
        (*env)->CallVoidMethod(env, g_callback_obj, g_on_video, jSid, jData);
        (*env)->DeleteLocalRef(env, jData);
    }
    (*env)->DeleteLocalRef(env, jSid);

    release_env(attached);
}

static void c_on_control(const char* sid, const char* json_str, int len) {
    if (!g_callback_obj || !g_on_control || !json_str) return;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) return;

    jstring jSid = (*env)->NewStringUTF(env, sid ? sid : "");
    jstring jJson = (*env)->NewStringUTF(env, json_str);
    (*env)->CallVoidMethod(env, g_callback_obj, g_on_control, jSid, jJson);
    (*env)->DeleteLocalRef(env, jSid);
    (*env)->DeleteLocalRef(env, jJson);

    release_env(attached);
}

static void c_on_keyframe(void) {
    if (!g_callback_obj || !g_on_keyframe) return;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) return;

    (*env)->CallVoidMethod(env, g_callback_obj, g_on_keyframe);
    release_env(attached);
}

static int c_on_input(int kind, int a, int b, double fx, double fy, const char* text) {
    if (!g_callback_obj || !g_on_input) return -95;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) return -95;

    jstring jText = (*env)->NewStringUTF(env, text ? text : "");
    jint rc = (*env)->CallIntMethod(env, g_callback_obj, g_on_input, (jint)kind, (jint)a, (jint)b, (jdouble)fx, (jdouble)fy, jText);
    (*env)->DeleteLocalRef(env, jText);

    release_env(attached);
    return (int)rc;
}

static void c_on_audio(const int16_t* pcm, int samples) {
    if (!g_callback_obj || !g_on_audio || !pcm || samples <= 0) return;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) return;

    jshortArray arr = (*env)->NewShortArray(env, samples);
    if (arr) {
        (*env)->SetShortArrayRegion(env, arr, 0, samples, (const jshort*)pcm);
        (*env)->CallVoidMethod(env, g_callback_obj, g_on_audio, arr);
        (*env)->DeleteLocalRef(env, arr);
    }
    release_env(attached);
}

static int c_on_capture(int* width, int* height, uint8_t** out_buf, int* out_len) {
    if (!g_callback_obj || !g_on_snapshot || !width || !height || !out_buf || !out_len) {
        LOGE("c_on_capture not ready: obj=%p method=%p", g_callback_obj, g_on_snapshot);
        return -11;
    }
    *width = 0; *height = 0; *out_buf = NULL; *out_len = 0;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) {
        LOGE("c_on_capture acquire_env failed");
        return -11;
    }

    int rc = -11;
    jbyteArray arr = (jbyteArray)(*env)->CallObjectMethod(env, g_callback_obj, g_on_snapshot);
    if (!arr) {
        LOGE("c_on_capture java onSnapshotRequested returned NULL");
    }
    if (arr) {
        jsize len = (*env)->GetArrayLength(env, arr);
        if (len > 8) {
            uint8_t hdr[8];
            (*env)->GetByteArrayRegion(env, arr, 0, 8, (jbyte*)hdr);
            int w = (int)(hdr[0] | (hdr[1] << 8) | (hdr[2] << 16) | (hdr[3] << 24));
            int h = (int)(hdr[4] | (hdr[5] << 8) | (hdr[6] << 16) | (hdr[7] << 24));
            int pixLen = len - 8;
            if (w > 0 && h > 0 && pixLen >= w * h * 4) {
                uint8_t* buf = (uint8_t*)malloc((size_t)pixLen);
                if (buf) {
                    (*env)->GetByteArrayRegion(env, arr, 8, pixLen, (jbyte*)buf);
                    *width = w;
                    *height = h;
                    *out_buf = buf;
                    *out_len = pixLen;
                    rc = 0;
                }
            }
        }
        (*env)->DeleteLocalRef(env, arr);
    }
    release_env(attached);
    return rc;
}

static int c_on_clip_read(char* out_buf, int out_cap) {
    if (!g_callback_obj || !g_on_clip_read || !out_buf || out_cap <= 1) return -95;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) return -95;
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_callback_obj, g_on_clip_read);
    if (!res) {
        release_env(attached);
        return -1;
    }
    const char* utf = (*env)->GetStringUTFChars(env, res, NULL);
    int len = 0;
    if (utf) {
        len = (int)strlen(utf);
        if (len >= out_cap) len = out_cap - 1;
        memcpy(out_buf, utf, (size_t)len);
        out_buf[len] = '\0';
        (*env)->ReleaseStringUTFChars(env, res, utf);
    }
    (*env)->DeleteLocalRef(env, res);
    release_env(attached);
    return len;
}

static int c_on_clip_write(const char* text) {
    if (!g_callback_obj || !g_on_clip_write || !text) return -95;
    jboolean attached = JNI_FALSE;
    JNIEnv* env = acquire_env(&attached);
    if (!env) return -95;
    jstring jText = (*env)->NewStringUTF(env, text);
    jint rc = (*env)->CallIntMethod(env, g_callback_obj, g_on_clip_write, jText);
    if (jText) (*env)->DeleteLocalRef(env, jText);
    release_env(attached);
    return (int)rc;
}

JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM* vm, void* reserved) {
    g_vm = vm;
    return JNI_VERSION_1_6;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeVersion(JNIEnv* env, jobject thiz) {
    return (jint)ND_Version();
}

JNIEXPORT void JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeRegisterCallbacks(JNIEnv* env, jobject thiz, jobject cb) {
    if (g_callback_obj) {
        (*env)->DeleteGlobalRef(env, g_callback_obj);
        g_callback_obj = NULL;
    }
    if (!cb) {
        ND_RegisterCallbacks(NULL, NULL, NULL, NULL, NULL, NULL);
        ND_RegisterCaptureCallback(NULL);
        ND_RegisterClipboardCallback(NULL, NULL);
        return;
    }
    g_callback_obj = (*env)->NewGlobalRef(env, cb);
    jclass cls = (*env)->GetObjectClass(env, cb);
    g_on_event = (*env)->GetMethodID(env, cls, "onCoreEvent", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V");
    g_on_video = (*env)->GetMethodID(env, cls, "onVideoFrame", "(Ljava/lang/String;[B)V");
    g_on_control = (*env)->GetMethodID(env, cls, "onControlMessage", "(Ljava/lang/String;Ljava/lang/String;)V");
    g_on_keyframe = (*env)->GetMethodID(env, cls, "onKeyframeRequested", "()V");
    g_on_input = (*env)->GetMethodID(env, cls, "onInputEvent", "(IIIDDLjava/lang/String;)I");
    g_on_audio = (*env)->GetMethodID(env, cls, "onAudioPCM", "([S)V");
    g_on_snapshot = (*env)->GetMethodID(env, cls, "onSnapshotRequested", "()[B");
    g_on_clip_read = (*env)->GetMethodID(env, cls, "onClipboardRead", "()Ljava/lang/String;");
    g_on_clip_write = (*env)->GetMethodID(env, cls, "onClipboardWrite", "(Ljava/lang/String;)I");
    (*env)->DeleteLocalRef(env, cls);

    ND_RegisterCallbacks(c_on_event, c_on_video, c_on_control, c_on_keyframe, c_on_input, c_on_audio);
    ND_RegisterCaptureCallback(c_on_capture);
    ND_RegisterClipboardCallback(c_on_clip_read, c_on_clip_write);
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeInit(
    JNIEnv* env, jobject thiz, jstring serverUrl, jstring caPem, jstring accessKey, jbyteArray privKey) {
    const char* srv = serverUrl ? (*env)->GetStringUTFChars(env, serverUrl, NULL) : "";
    const char* pem = caPem ? (*env)->GetStringUTFChars(env, caPem, NULL) : "";
    const char* key = accessKey ? (*env)->GetStringUTFChars(env, accessKey, NULL) : "";

    jbyte* pkBytes = NULL;
    jsize pkLen = 0;
    if (privKey) {
        pkLen = (*env)->GetArrayLength(env, privKey);
        pkBytes = (*env)->GetByteArrayElements(env, privKey, NULL);
    }

    int rc = ND_Init((char*)srv, (char*)pem, (char*)key, (uint8_t*)pkBytes, (int)pkLen);

    if (privKey && pkBytes) (*env)->ReleaseByteArrayElements(env, privKey, pkBytes, JNI_ABORT);
    if (serverUrl) (*env)->ReleaseStringUTFChars(env, serverUrl, srv);
    if (caPem) (*env)->ReleaseStringUTFChars(env, caPem, pem);
    if (accessKey) (*env)->ReleaseStringUTFChars(env, accessKey, key);
    return (jint)rc;
}

JNIEXPORT jbyteArray JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeGetPrivateKey(JNIEnv* env, jobject thiz) {
    uint8_t buf[64];
    int n = ND_GetPrivateKey(buf, sizeof(buf));
    if (n <= 0) return NULL;
    jbyteArray out = (*env)->NewByteArray(env, n);
    if (out) {
        (*env)->SetByteArrayRegion(env, out, 0, n, (const jbyte*)buf);
    }
    memset(buf, 0, sizeof(buf));
    return out;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeStart(JNIEnv* env, jobject thiz) {
    return (jint)ND_Start();
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeReconnect(JNIEnv* env, jobject thiz) {
    return (jint)ND_Reconnect();
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeStop(JNIEnv* env, jobject thiz) {
    return (jint)ND_Stop();
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeShutdown(JNIEnv* env, jobject thiz) {
    return (jint)ND_Shutdown();
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeGetState(JNIEnv* env, jobject thiz) {
    return (jint)ND_GetState();
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeApproveSession(
    JNIEnv* env, jobject thiz, jstring sid, jstring reqId, jint role) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    const char* r = reqId ? (*env)->GetStringUTFChars(env, reqId, NULL) : "";
    int rc = ND_ApproveSession((char*)s, (char*)r, (int)role);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    if (reqId) (*env)->ReleaseStringUTFChars(env, reqId, r);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeDisconnect(JNIEnv* env, jobject thiz, jstring sid) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    int rc = ND_Disconnect((char*)s);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeConnect(JNIEnv* env, jobject thiz, jstring targetId) {
    const char* t = targetId ? (*env)->GetStringUTFChars(env, targetId, NULL) : "";
    int rc = ND_Connect((char*)t);
    if (targetId) (*env)->ReleaseStringUTFChars(env, targetId, t);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSendControl(JNIEnv* env, jobject thiz, jstring sid, jstring jsonStr) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    const char* j = jsonStr ? (*env)->GetStringUTFChars(env, jsonStr, NULL) : "";
    int len = (int)strlen(j);
    int rc = ND_SendControl((char*)s, (char*)j, len);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    if (jsonStr) (*env)->ReleaseStringUTFChars(env, jsonStr, j);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeVideoFeedback(
    JNIEnv* env, jobject thiz, jstring sid, jlong session, jlong epoch, jint decoded) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    int rc = ND_VideoFeedback((char*)s, (uint64_t)session, (uint64_t)epoch, (int)decoded);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSetHostResolution(JNIEnv* env, jobject thiz, jint w, jint h) {
    return (jint)ND_SetHostResolution((int)w, (int)h);
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativePushEncodedH264Frame(
    JNIEnv* env, jobject thiz, jobject directBuffer, jint offset, jint length, jint isKey, jlong timestampMs) {
    if (!directBuffer || length <= 0) return -22;
    uint8_t* ptr = (uint8_t*)(*env)->GetDirectBufferAddress(env, directBuffer);
    if (!ptr) return -22;
    return (jint)ND_PushEncodedH264Frame(ptr + offset, (int)length, (int)isKey, (uint32_t)timestampMs);
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSetReceiveDir(JNIEnv* env, jobject thiz, jstring dir) {
    const char* d = dir ? (*env)->GetStringUTFChars(env, dir, NULL) : "";
    int rc = ND_SetReceiveDir((char*)d);
    if (dir) (*env)->ReleaseStringUTFChars(env, dir, d);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSetAudioEnabled(JNIEnv* env, jobject thiz, jstring sid, jint enabled) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    int rc = ND_SetAudioEnabled((char*)s, (int)enabled);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSetAudioCaptureEnabled(JNIEnv* env, jobject thiz, jint enabled) {
    return (jint)ND_SetAudioCaptureEnabled((int)enabled);
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativePushAudioPCM(JNIEnv* env, jobject thiz, jshortArray pcm, jint count) {
    if (!pcm || count <= 0) return -22;
    jshort* ptr = (*env)->GetShortArrayElements(env, pcm, NULL);
    int rc = ND_PushAudioPCM((int16_t*)ptr, (int)count);
    (*env)->ReleaseShortArrayElements(env, pcm, ptr, JNI_ABORT);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSendFile(JNIEnv* env, jobject thiz, jstring sid, jstring path) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    const char* p = path ? (*env)->GetStringUTFChars(env, path, NULL) : "";
    int rc = ND_SendFile((char*)s, (char*)p);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    if (path) (*env)->ReleaseStringUTFChars(env, path, p);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeCancelFiles(JNIEnv* env, jobject thiz, jstring sid) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    int rc = ND_CancelFiles((char*)s);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSetHostPasswords(
    JNIEnv* env, jobject thiz, jstring viewPwd, jstring stdPwd, jstring adminPwd) {
    const char* vp = viewPwd ? (*env)->GetStringUTFChars(env, viewPwd, NULL) : "";
    const char* sp = stdPwd ? (*env)->GetStringUTFChars(env, stdPwd, NULL) : "";
    const char* ap = adminPwd ? (*env)->GetStringUTFChars(env, adminPwd, NULL) : "";
    int rc = ND_SetHostPasswords((char*)vp, (char*)sp, (char*)ap);
    if (viewPwd) (*env)->ReleaseStringUTFChars(env, viewPwd, vp);
    if (stdPwd) (*env)->ReleaseStringUTFChars(env, stdPwd, sp);
    if (adminPwd) (*env)->ReleaseStringUTFChars(env, adminPwd, ap);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSendChat(JNIEnv* env, jobject thiz, jstring sid, jstring msg) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    const char* m = msg ? (*env)->GetStringUTFChars(env, msg, NULL) : "";
    int rc = ND_SendChat((char*)s, (char*)m);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    if (msg) (*env)->ReleaseStringUTFChars(env, msg, m);
    return (jint)rc;
}

JNIEXPORT jstring JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeGetInboundSessionsJson(JNIEnv* env, jobject thiz) {
    char buf[4096];
    int n = ND_GetInboundSessionsJSON(buf, sizeof(buf));
    if (n <= 0) return (*env)->NewStringUTF(env, "[]");
    return (*env)->NewStringUTF(env, buf);
}

JNIEXPORT jstring JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeGetVideoDiagnosticsJson(JNIEnv* env, jobject thiz, jstring sid) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    char buf[4096];
    int n = ND_GetVideoDiagnosticsJSON((char*)s, buf, sizeof(buf));
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    if (n <= 0) return (*env)->NewStringUTF(env, "{}");
    return (*env)->NewStringUTF(env, buf);
}

JNIEXPORT jstring JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeLastError(JNIEnv* env, jobject thiz) {
    char buf[512];
    int n = ND_LastErrorCopy(buf, sizeof(buf));
    if (n <= 0) return (*env)->NewStringUTF(env, "");
    return (*env)->NewStringUTF(env, buf);
}

JNIEXPORT jstring JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeParseProfileJson(JNIEnv* env, jobject thiz, jstring rawStr) {
    const char* r = rawStr ? (*env)->GetStringUTFChars(env, rawStr, NULL) : "";
    char* buf = (char*)malloc(32768);
    if (!buf) {
        if (rawStr) (*env)->ReleaseStringUTFChars(env, rawStr, r);
        return NULL;
    }
    int n = ND_ParseProfileJSON((char*)r, buf, 32768);
    if (rawStr) (*env)->ReleaseStringUTFChars(env, rawStr, r);
    jstring res = (n > 0) ? (*env)->NewStringUTF(env, buf) : NULL;
    free(buf);
    return res;
}

JNIEXPORT jstring JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeExportProfileJson(
    JNIEnv* env, jobject thiz, jstring server, jstring caPem, jstring accessKey) {
    const char* s = server ? (*env)->GetStringUTFChars(env, server, NULL) : "";
    const char* c = caPem ? (*env)->GetStringUTFChars(env, caPem, NULL) : "";
    const char* k = accessKey ? (*env)->GetStringUTFChars(env, accessKey, NULL) : "";
    char* buf = (char*)malloc(32768);
    if (!buf) {
        if (server) (*env)->ReleaseStringUTFChars(env, server, s);
        if (caPem) (*env)->ReleaseStringUTFChars(env, caPem, c);
        if (accessKey) (*env)->ReleaseStringUTFChars(env, accessKey, k);
        return NULL;
    }
    int n = ND_ExportProfileJSON((char*)s, (char*)c, (char*)k, buf, 32768);
    if (server) (*env)->ReleaseStringUTFChars(env, server, s);
    if (caPem) (*env)->ReleaseStringUTFChars(env, caPem, c);
    if (accessKey) (*env)->ReleaseStringUTFChars(env, accessKey, k);
    jstring res = (n > 0) ? (*env)->NewStringUTF(env, buf) : NULL;
    free(buf);
    return res;
}

JNIEXPORT jstring JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSummarizeCaPem(JNIEnv* env, jobject thiz, jstring caPem) {
    const char* c = caPem ? (*env)->GetStringUTFChars(env, caPem, NULL) : "";
    char buf[2048];
    int n = ND_SummarizeCAPEM((char*)c, buf, sizeof(buf));
    if (caPem) (*env)->ReleaseStringUTFChars(env, caPem, c);
    if (n <= 0) return NULL;
    return (*env)->NewStringUTF(env, buf);
}

JNIEXPORT void JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeNotifyClipboardChanged(JNIEnv* env, jobject thiz) {
    ND_NotifyClipboardChanged();
}

JNIEXPORT void JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeSetClipboardCapabilities(JNIEnv* env, jobject thiz, jint autoWatch) {
    ND_SetClipboardCapabilities((int)autoWatch);
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeClipAttach(JNIEnv* env, jobject thiz, jstring sid, jint allowed) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    int rc = ND_ClipAttach((char*)s, (int)allowed);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeClipSetAuto(JNIEnv* env, jobject thiz, jstring sid, jint enabled, jint allowed) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    int rc = ND_ClipSetAuto((char*)s, (int)enabled, (int)allowed);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeClipManualPush(JNIEnv* env, jobject thiz, jstring sid, jint paste) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    int rc = ND_ClipManualPush((char*)s, (int)paste);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeClipPull(JNIEnv* env, jobject thiz, jstring sid) {
    const char* s = sid ? (*env)->GetStringUTFChars(env, sid, NULL) : "";
    int rc = ND_ClipPull((char*)s);
    if (sid) (*env)->ReleaseStringUTFChars(env, sid, s);
    return (jint)rc;
}

JNIEXPORT jint JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeClipHandle(JNIEnv* env, jobject thiz, jstring sid, jstring jsonStr) {
    if (!sid || !jsonStr) return -1;
    const char* s = (*env)->GetStringUTFChars(env, sid, NULL);
    const char* j = (*env)->GetStringUTFChars(env, jsonStr, NULL);
    int len = (int)strlen(j);
    int rc = ND_ClipHandle((char*)s, (char*)j, len);
    (*env)->ReleaseStringUTFChars(env, sid, s);
    (*env)->ReleaseStringUTFChars(env, jsonStr, j);
    return (jint)rc;
}

JNIEXPORT void JNICALL
Java_com_nanodesk_android_NanoDeskCore_nativeClipDetach(JNIEnv* env, jobject thiz, jstring sid) {
    if (!sid) return;
    const char* s = (*env)->GetStringUTFChars(env, sid, NULL);
    ND_ClipDetach((char*)s);
    (*env)->ReleaseStringUTFChars(env, sid, s);
}
