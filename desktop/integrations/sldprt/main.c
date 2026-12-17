// One fixed translation per process. Only the input bytes and a configuration ID enter
// the embedded JS runtime. Never load code from disk or expose host APIs.
#include <quickjs.h>
#include <stdio.h>
#include <stdlib.h>

static const unsigned char reader[] = {
#include "reader.inc"
    0
};
enum { limit = 128 * 1024 * 1024 };

static JSValue read_input(JSContext *ctx) {
    FILE *file = fopen("input.sldprt", "rb");
    if (!file) return JS_UNDEFINED;
    long len = fseek(file, 0, SEEK_END) == 0 ? ftell(file) : -1;
    uint8_t *bytes = len > 0 && len <= limit ? malloc((size_t)len) : NULL;
    JSValue input = JS_UNDEFINED;
    if (bytes && fseek(file, 0, SEEK_SET) == 0 && fread(bytes, 1, len, file) == (size_t)len)
        input = JS_NewUint8ArrayCopy(ctx, bytes, len);
    free(bytes);
    fclose(file);
    return input;
}

static int write_field(JSContext *ctx, JSValueConst result, const char *key,
                       const char *path, size_t max) {
    JSValue field = JS_GetPropertyStr(ctx, result, key);
    size_t size = 0;
    const char *s = JS_IsString(field) ? JS_ToCStringLen(ctx, &size, field) : NULL;
    FILE *out = s && size && size <= max ? fopen(path, "wb") : NULL;
    int ok = 0;
    if (out) {
        ok = fwrite(s, 1, size, out) == size;
        if (fclose(out)) ok = 0;
    }
    if (s) JS_FreeCString(ctx, s);
    JS_FreeValue(ctx, field);
    return ok;
}

static int translate(JSContext *ctx, const char *config) {
    JSValue init = JS_Eval(ctx, (const char *)reader, sizeof(reader) - 1, "reader.js", JS_EVAL_TYPE_GLOBAL);
    if (JS_IsException(init)) return 1;
    JS_FreeValue(ctx, init);
    JSValue input = read_input(ctx);
    if (JS_IsException(input) || JS_IsUndefined(input)) return 1;
    JSValue global = JS_GetGlobalObject(ctx);
    JSValue fn = JS_GetPropertyStr(ctx, global, "translate");
    JSValue args[] = {input, JS_NewString(ctx, config)};
    JSValue result = JS_Call(ctx, fn, global, 2, args);
    JS_FreeValue(ctx, args[1]);
    JS_FreeValue(ctx, fn);
    JS_FreeValue(ctx, global);
    JS_FreeValue(ctx, input);
    int ok = !JS_IsException(result) &&
             write_field(ctx, result, "text", "model.step", limit) &&
             write_field(ctx, result, "summary", "summary.json", 4096);
    JS_FreeValue(ctx, result);
    return !ok;
}

int main(int argc, char **argv) {
    if (argc > 2) return 1;
    JSRuntime *rt = JS_NewRuntime();
    if (!rt) return 1;
    JS_SetMemoryLimit(rt, 768u << 20);
    JS_SetMaxStackSize(rt, 4u << 20);
    JSContext *ctx = JS_NewContext(rt);
    int status = 1;
    if (ctx) {
        status = translate(ctx, argc == 2 ? argv[1] : "");
        if (status && JS_HasException(ctx)) {
            JSValue error = JS_GetException(ctx);
            const char *msg = JS_ToCString(ctx, error);
            if (msg) {
                fprintf(stderr, "%.2048s", msg);
                JS_FreeCString(ctx, msg);
            }
            JS_FreeValue(ctx, error);
        }
        JS_FreeContext(ctx);
    }
    JS_FreeRuntime(rt);
    return status;
}
