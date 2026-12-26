//go:build darwin && cgo

#import <AppKit/AppKit.h>
extern void openSolidProgressCancel(uintptr_t handle);

@interface OSProgressPanel : NSPanel {
@public
    NSWindow *owner;
    NSTextField *heading, *stage;
    NSProgressIndicator *bar;
    NSButton *cancelButton;
}
@end
@implementation OSProgressPanel
- (void)cancelOperation:(id)sender {
    if (!cancelButton.hidden) openSolidProgressCancel((uintptr_t)self);
}
@end

// A non-blocking AppKit sheet leaves the main run loop available for
// animation, canvas presentation and completion callbacks from the worker.
uintptr_t openSolidProgress(uintptr_t owner, const char *cancel) {
    NSWindow *window = (NSWindow *)owner;
    if (!window || window.attachedSheet) return 0;
    OSProgressPanel *panel = [[OSProgressPanel alloc] initWithContentRect:NSMakeRect(0,0,376,112)
        styleMask:NSWindowStyleMaskTitled backing:NSBackingStoreBuffered defer:NO];
    panel.releasedWhenClosed = NO;
    panel.hidesOnDeactivate = NO;
    panel->heading = [NSTextField labelWithString:@""];
    panel->heading.frame = NSMakeRect(24,70,328,20);
    panel->heading.font = [NSFont boldSystemFontOfSize:NSFont.systemFontSize];
    [panel.contentView addSubview:panel->heading];
    panel->cancelButton = [NSButton buttonWithTitle:[NSString stringWithUTF8String:cancel] target:panel action:@selector(cancelOperation:)];
    panel->cancelButton.frame = NSMakeRect(260,65,98,28);
    panel->cancelButton.keyEquivalent = @"\033";
    panel->cancelButton.hidden = YES;
    [panel.contentView addSubview:panel->cancelButton];
    panel->stage = [NSTextField labelWithString:@""];
    panel->stage.frame = NSMakeRect(24,19,328,18);
    panel->stage.font = [NSFont systemFontOfSize:NSFont.smallSystemFontSize];
    panel->stage.textColor = NSColor.secondaryLabelColor;
    [panel.contentView addSubview:panel->stage];
    panel->bar = [[[NSProgressIndicator alloc] initWithFrame:NSMakeRect(24,43,328,18)] autorelease];
    panel->bar.style = NSProgressIndicatorStyleBar;
    panel->bar.indeterminate = YES;
    [panel.contentView addSubview:panel->bar];
    panel->owner = window;
    return (uintptr_t)panel;
}

void openSolidProgressCancelable(uintptr_t handle, int enabled) {
    OSProgressPanel *panel = (OSProgressPanel *)handle;
    panel->cancelButton.hidden = !enabled;
    panel->heading.frame = NSMakeRect(24,70,enabled ? 230 : 328,20);
}

void openSolidProgressUpdate(uintptr_t handle, const char *title, const char *detail) {
    OSProgressPanel *panel = (OSProgressPanel *)handle;
    panel->heading.stringValue = [NSString stringWithUTF8String:title];
    panel->stage.stringValue = [NSString stringWithUTF8String:detail];
    [panel->bar setAccessibilityLabel:panel->heading.stringValue];
    [panel->bar setAccessibilityHelp:panel->stage.stringValue];
    // Populate both labels before AppKit captures the sheet animation.
    if (panel->owner) {
        [panel->owner beginSheet:panel completionHandler:nil];
        panel->owner = nil;
        [panel->bar startAnimation:nil];
    }
}

void openSolidProgressClose(uintptr_t handle) {
    OSProgressPanel *panel = (OSProgressPanel *)handle;
    [panel->bar stopAnimation:nil];
    [panel.sheetParent endSheet:panel];
    [panel release];
}
