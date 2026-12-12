#include <jni.h>
#include <stdlib.h>
#include "_cgo_export.h"

JNIEXPORT jstring JNICALL Java_com_musicdl_app_Backend_startNative(
        JNIEnv *env, jobject self, jstring files, jstring cache, jstring libs) {
    const char *f = (*env)->GetStringUTFChars(env, files, NULL);
    const char *c = f ? (*env)->GetStringUTFChars(env, cache, NULL) : NULL;
    const char *l = c ? (*env)->GetStringUTFChars(env, libs, NULL) : NULL;
    char *url = l ? musicdlStart((char *)f, (char *)c, (char *)l) : NULL;
    if (l) (*env)->ReleaseStringUTFChars(env, libs, l);
    if (c) (*env)->ReleaseStringUTFChars(env, cache, c);
    if (f) (*env)->ReleaseStringUTFChars(env, files, f);
    if (!url) return NULL;
    jstring result = (*env)->NewStringUTF(env, url);
    free(url);
    return result;
}

JNIEXPORT jint JNICALL Java_com_musicdl_app_Backend_checkToolsNative(JNIEnv *env, jobject self) {
    return musicdlCheckTools();
}
