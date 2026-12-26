// Standalone AppKit test. Drive the same sheet as the desktop app without
// sending input to other windows or requiring Accessibility permissions.
#import "../progress_darwin.m"
#include <assert.h>

static uintptr_t canceled;
static unsigned calls;

void openSolidProgressCancel(uintptr_t handle) {
    canceled = handle;
    ++calls;
}

int main(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
        NSWindow *owner = [[NSWindow alloc] initWithContentRect:NSMakeRect(0,0,520,320)
            styleMask:NSWindowStyleMaskTitled backing:NSBackingStoreBuffered defer:NO];
        owner.releasedWhenClosed = NO;
        [owner orderFront:nil];
        uintptr_t handle = openSolidProgress((uintptr_t)owner, "取消");
        assert(handle != 0);
        OSProgressPanel *sheet = (OSProgressPanel *)handle;
        openSolidProgressUpdate(handle, "撤销", "正在重建历史状态");
        assert(owner.attachedSheet == sheet && sheet->cancelButton.hidden);
        assert(openSolidProgress((uintptr_t)owner, "取消") == 0);
        openSolidProgressCancelable(handle, 1);
        openSolidProgressUpdate(handle, "导出精确模型", "正在转换并回读校验几何…");
        assert(!sheet->cancelButton.hidden && sheet->cancelButton.enabled);
        assert([sheet->cancelButton.title isEqualToString:@"取消"]);
        assert(!NSIntersectsRect(sheet->heading.frame, sheet->cancelButton.frame));
        [sheet->cancelButton performClick:nil];
        assert(canceled == handle && calls == 1);
        NSEvent *escape = [NSEvent keyEventWithType:NSEventTypeKeyDown location:NSZeroPoint
            modifierFlags:0 timestamp:NSProcessInfo.processInfo.systemUptime
            windowNumber:sheet.windowNumber context:nil characters:@"\033"
            charactersIgnoringModifiers:@"\033" isARepeat:NO keyCode:53];
        assert([sheet performKeyEquivalent:escape] && calls == 2);
        openSolidProgressCancelable(handle, 0);
        openSolidProgressUpdate(handle, "撤销", "正在显示文档");
        [sheet cancelOperation:nil];
        assert(sheet->cancelButton.hidden && calls == 2);
        openSolidProgressClose(handle);
        [owner close];
        [owner release];
    }
    return 0;
}
