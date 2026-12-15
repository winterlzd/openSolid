//go:build darwin && cgo

#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#import <WebKit/WebKit.h>

// WKUserContentController owns the handler. All callbacks run on the main
// thread. Only a fixed wake message crosses from the page to the display link.
API_AVAILABLE(macos(14.0))
@interface OSViewportClock : NSObject <WKScriptMessageHandler>
@property(nonatomic, retain) WKWebView *web;
@property(nonatomic, retain) CADisplayLink *link;
@property(nonatomic) BOOL requested;
@end

@implementation OSViewportClock
- (void)userContentController:(WKUserContentController *)controller
      didReceiveScriptMessage:(WKScriptMessage *)message {
    if (!message.frameInfo.mainFrame || message.webView != self.web || ![message.body isEqual:@"frame"]) return;
    self.requested = YES;
    self.link.paused = NO;
}

- (void)tick:(CADisplayLink *)sender {
    if (!self.requested) {
        sender.paused = YES;
        return;
    }
    self.requested = NO;
    [self.web evaluateJavaScript:@"window.dispatchEvent(new Event('opensolid-display-frame'))" completionHandler:nil];
}

- (void)close:(NSNotification *)note {
    [[NSNotificationCenter defaultCenter] removeObserver:self];
    [self.link invalidate];
    self.link = nil;
    WKUserContentController *controller = self.web.configuration.userContentController;
    self.web = nil;
    [controller removeScriptMessageHandlerForName:@"openSolidDisplay"];
}
@end

static WKWebView *findViewport(NSView *view) {
    if ([view isKindOfClass:[WKWebView class]]) return (WKWebView *)view;
    for (NSView *child in view.subviews) {
        WKWebView *web = findViewport(child);
        if (web) return web;
    }
    return nil;
}

void openSolidInstallDisplayLink(uintptr_t handle) {
    if (@available(macOS 14.0, *)) {
        NSWindow *window = (NSWindow *)handle;
        WKWebView *web = findViewport(window.contentView);
        if (!web) return;
        OSViewportClock *clock = [[OSViewportClock alloc] init];
        clock.web = web;
        clock.link = [window displayLinkWithTarget:clock selector:@selector(tick:)];
        clock.link.preferredFrameRateRange = CAFrameRateRangeMake(30, 120, 120);
        clock.link.paused = YES;
        [clock.link addToRunLoop:NSRunLoop.mainRunLoop forMode:NSRunLoopCommonModes];
        [[NSNotificationCenter defaultCenter] addObserver:clock selector:@selector(close:)
            name:NSWindowWillCloseNotification object:window];
        [web.configuration.userContentController addScriptMessageHandler:clock name:@"openSolidDisplay"];
        [clock release];
    }
}
