// Exercise the real AppKit controls in an isolated process on the main thread.
#import "../home_darwin.m"
#include <assert.h>

static const char *command;
static long selection;
void openSolidHomeAction(uintptr_t token, const char *action, long index) {
    assert(token == 123);
    command = action;
    selection = index;
}

int main(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
        NSString *preview = NSProcessInfo.processInfo.environment[@"OPEN_SOLID_HOME_PREVIEW"];
        if (preview.length) {
            NSApp.applicationIconImage = [[[NSImage alloc] initWithContentsOfFile:@"build/darwin-arm64/openSolid.app/Contents/Resources/icon.png"] autorelease];
        }
        uintptr_t handle = openSolidHomeCreate(123);
        OSHomeWindow *home = (OSHomeWindow *)handle;
        if (NSProcessInfo.processInfo.environment[@"OPEN_SOLID_HOME_LIGHT"]) {
            home.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
        }
        assert(!home.visible);
        NSDictionary *data = @{@"title":@"openSolid 主页", @"actions":@[@"零件",@"装配体",@"工程图",@"打开…"],
            @"home":@"主页", @"recent":@"最近", @"close":@"关闭主页", @"new":@"新建", @"all":@"全部查看 ›",
            @"resources":@"资源", @"noFolders":@"暂无最近文件夹", @"noRecovery":@"没有可恢复的文档",
            @"folder":@"最近文件夹", @"folders":@[@"/Models"], @"settings":@"设置", @"github":@"GitHub 项目",
            @"documents":@"最近文档", @"recover":@"恢复文档", @"recovery":@NO,
            @"search":@"搜索名称或路径", @"empty":@"暂无最近文档", @"noMatch":@"没有匹配的文档", @"error":@"",
            @"rows":@[@{@"index":@0, @"title":@"支架.osd", @"path":@"/Models", @"date":@"今天 11:00"},
                      @{@"index":@1, @"title":@"Housing", @"path":@"自动恢复副本", @"date":@"今天 10:00", @"badge":@"恢复"},
                      @{@"index":@2, @"title":@"机架.osa", @"kind":@"assembly", @"path":@"/Models", @"date":@"2026/12/26  17:35"},
                      @{@"index":@3, @"title":@"装配图.osdrw", @"kind":@"drawing", @"path":@"/Models", @"date":@"2026/12/26  15:26"},
                      @{@"index":@4, @"title":@"定位块.osd", @"path":@"/Models", @"date":@"2026/12/26  14:01"}]};
        [home update:data];
        openSolidHomeShow(handle);
        [home display];
        if (preview.length) {
            NSView *view = home.contentView.superview;
            NSBitmapImageRep *rep = [view bitmapImageRepForCachingDisplayInRect:view.bounds];
            [view cacheDisplayInRect:view.bounds toBitmapImageRep:rep];
            [[rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}] writeToFile:preview atomically:YES];
        }
        assert(home.visible && home.styleMask & NSWindowStyleMaskClosable);
        NSTableView *table = [home valueForKey:@"table"];
        NSSearchField *search = [home valueForKey:@"search"];
        NSTableView *folders = [home valueForKey:@"folders"];
        NSButton *all = [home valueForKey:@"viewAll"];
        NSSegmentedControl *mode = [home valueForKey:@"mode"];
        assert(table.numberOfRows == 5 && search.hidden && mode.selectedSegment == 0);
        NSRect list = table.enclosingScrollView.frame;
        assert(NSMaxY(folders.enclosingScrollView.frame) < NSMinY(list));
        [all performClick:nil];
        assert(!search.hidden && folders.enclosingScrollView.hidden && mode.selectedSegment == 1);
        assert(NSHeight(table.enclosingScrollView.frame) > NSHeight(list));
        search.stringValue = @"housing";
        [home controlTextDidChange:[NSNotification notificationWithName:NSControlTextDidChangeNotification object:search]];
        assert(table.numberOfRows == 1);
        [table selectRowIndexes:[NSIndexSet indexSetWithIndex:0] byExtendingSelection:NO];
        [table sendAction:table.action to:table.target];
        assert(!strcmp(command,"document") && selection == 1);
        mode.selectedSegment = 0;
        [mode sendAction:mode.action to:mode.target];
        assert(search.hidden && !folders.enclosingScrollView.hidden && table.numberOfRows == 5);
        [folders selectRowIndexes:[NSIndexSet indexSetWithIndex:0] byExtendingSelection:NO];
        [folders sendAction:folders.action to:folders.target];
        assert(!strcmp(command,"folder") && selection == 0);
        NSInteger buttons = 0;
        NSRect previous = NSZeroRect;
        for (NSView *view in home.contentView.subviews) {
            if (![view isKindOfClass:NSButton.class] || [(NSButton *)view action] != @selector(createOrOpen:)) continue;
            assert(!view.hidden && NSMinY(view.frame) > NSMaxY(list));
            assert(!buttons || (NSMinX(view.frame) > NSMaxX(previous) && NSMinY(previous) == NSMinY(view.frame)));
            previous = view.frame;
            buttons++;
            if ([[(NSButton *)view title] isEqual:@"装配体"]) [(NSButton *)view performClick:nil];
        }
        assert(buttons == 4 && !strcmp(command,"assembly"));
        [home setContentSize:home.contentMinSize];
        [home display];
        assert(NSMaxX(table.enclosingScrollView.frame) <= NSWidth(home.contentView.bounds));
        assert(NSHeight(table.enclosingScrollView.frame) > 100);
        assert(NSMaxY(folders.enclosingScrollView.frame) < NSMinY(table.enclosingScrollView.frame));
        [home performClose:nil];
        assert(!home.visible && !strcmp(command,"close"));
        [home update:data];
        openSolidHomeShow(handle);
        assert(home.visible && table.numberOfRows == 5);
        NSMutableDictionary *recovery = [data mutableCopy];
        recovery[@"recovery"] = @YES;
        recovery[@"rows"] = @[];
        [home update:recovery];
        assert(!search.hidden && table.numberOfRows == 0 && mode.selectedSegment == 1);
        assert([[[home valueForKey:@"empty"] stringValue] isEqual:@"没有可恢复的文档"]);
        mode.selectedSegment = 0;
        [mode sendAction:mode.action to:mode.target];
        assert(!strcmp(command,"home"));
        [recovery release];
        [home update:data];
        assert(search.hidden && table.numberOfRows == 5 && !folders.enclosingScrollView.hidden);
        openSolidHomeHide(handle);
        assert(!home.visible);
        openSolidHomeDestroy(handle);
    }
    return 0;
}
