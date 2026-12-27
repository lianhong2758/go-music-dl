#include <jni.h>
#include <stdlib.h>
#include "_cgo_export.h"

// Backend is a process-wide Kotlin singleton. Resolve the method on the
// Java thread, since Go workers do not have the application class loader.
static JavaVM *vm;
static jobject backend;
static jmethodID install;

int musicdlInstall(const char *name) {
    JNIEnv *env = NULL;
    jint status = (*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6);
    if (status == JNI_EDETACHED) {
        if ((*vm)->AttachCurrentThread(vm, &env, NULL) != JNI_OK) return -1;
    } else if (status != JNI_OK) return -1;
    jstring file = (*env)->NewStringUTF(env, name);
    jint result = file ? (*env)->CallIntMethod(env, backend, install, file) : -1;
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        result = -1;
    }
    if (file) (*env)->DeleteLocalRef(env, file);
    if (status == JNI_EDETACHED) (*vm)->DetachCurrentThread(vm);
    return result;
}

JNIEXPORT jstring JNICALL Java_com_musicdl_app_Backend_startNative(
        JNIEnv *env, jobject self, jstring files, jstring cache, jstring libs) {
    if (!backend) {
        if ((*env)->GetJavaVM(env, &vm) != JNI_OK) return NULL;
        jclass cls = (*env)->GetObjectClass(env, self);
        if (!cls) return NULL;
        install = (*env)->GetMethodID(env, cls, "installUpdate", "(Ljava/lang/String;)I");
        (*env)->DeleteLocalRef(env, cls);
        if (!install) return NULL;
        backend = (*env)->NewGlobalRef(env, self);
        if (!backend) return NULL;
    }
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
