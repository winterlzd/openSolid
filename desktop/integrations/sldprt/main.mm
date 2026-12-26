// Standalone one-job translator. Only the signed, embedded reader is executed.
// Go stages the source in a fresh directory and checks the result with OCCT.
#import <Foundation/Foundation.h>
#import <JavaScriptCore/JavaScriptCore.h>
#include <mach-o/getsect.h>
#include <mach-o/ldsyms.h>
#include <sys/resource.h>

static int translate(NSString *config) {
    constexpr NSUInteger limit = 128u << 20;
    unsigned long size = 0;
    auto bytes = getsectiondata(&_mh_execute_header, "__TEXT", "__sldprt", &size);
    NSString *script = [[NSString alloc] initWithBytes:bytes length:size encoding:NSUTF8StringEncoding];
    const bool write = [config isEqualToString:@"--write-bodies"];
    NSData *input = [NSData dataWithContentsOfFile:write ? @"input.step" : @"input.sldprt" options:NSDataReadingMappedIfSafe error:nil];
    if (!script || !input.length || input.length > limit) return 1;
    JSContext *ctx = [JSContext new];
    [ctx evaluateScript:script];
    if (ctx.exception || ctx[@"translate"].isUndefined) return 1;
    JSValue *array = [ctx[@"Uint8Array"] constructWithArguments:@[@(input.length)]];
    if (ctx.exception) return 1;
    JSGlobalContextRef context = ctx.JSGlobalContextRef;
    auto obj = JSValueToObject(context, array.JSValueRef, nullptr);
    if (!obj || JSObjectGetTypedArrayByteLength(context, obj, nullptr) != input.length) return 1;
    void *dst = JSObjectGetTypedArrayBytesPtr(context, obj, nullptr);
    if (!dst) return 1;
    memcpy(dst, input.bytes, input.length);
    JSValue *result = [ctx[write ? @"encodeFeatureBodies" : @"translate"] callWithArguments:@[array, config]];
    if (ctx.exception) {
        fprintf(stderr, "%.2048s", ctx.exception.toString.UTF8String);
        return 1;
    }
    JSValue *bodies = write ? result : result[@"retained"];
    if (write || !bodies.isUndefined) {
        auto binary = JSValueToObject(context, bodies.JSValueRef, nullptr);
        size_t n = binary ? JSObjectGetTypedArrayByteLength(context, binary, nullptr) : 0;
        if (!n || n > limit) return 1;
        auto data = JSObjectGetTypedArrayBytesPtr(context, binary, nullptr);
        if (!data || ![[NSData dataWithBytes:data length:n] writeToFile:@"bodies.bin" options:NSDataWritingWithoutOverwriting error:nil]) return 1;
        if (write) return 0;
    }
    NSData *step = [result[@"text"].toString dataUsingEncoding:NSUTF8StringEncoding];
    NSData *summary = [result[@"summary"].toString dataUsingEncoding:NSUTF8StringEncoding];
    if (!step.length || step.length > limit || !summary.length || summary.length > 4096 ||
        ![step writeToFile:@"model.step" options:NSDataWritingWithoutOverwriting error:nil] ||
        ![summary writeToFile:@"summary.json" options:NSDataWritingWithoutOverwriting error:nil]) return 1;
    return 0;
}

int main(int argc, char **argv) {
    if (argc > 2) return 1;
    @autoreleasepool {
        struct rlimit cpu = {110, 115};
        setrlimit(RLIMIT_CPU, &cpu);
        return translate(argc == 2 ? [NSString stringWithUTF8String:argv[1]] : @"");
    }
}
