//go:build darwin && cgo

#import <AppKit/AppKit.h>
#import <CoreText/CoreText.h>

@interface OSSettingsView : NSView
@end
@implementation OSSettingsView
- (BOOL)isFlipped { return YES; }
@end

// Match the selection to the system accent even when the first responder
// moves to an input on the right or the sidebar uses an opaque material.
@interface OSSettingsRow : NSTableRowView
@end
@implementation OSSettingsRow
- (void)drawSelectionInRect:(NSRect)dirtyRect {
    [[NSColor.controlAccentColor colorWithAlphaComponent:0.17] setFill];
    [[NSBezierPath bezierPathWithRoundedRect:NSInsetRect(self.bounds,9,1) xRadius:7 yRadius:7] fill];
}
- (NSBackgroundStyle)interiorBackgroundStyle { return NSBackgroundStyleNormal; }
@end

static NSTextField *caption(NSView *view, NSString *title, NSRect rect, NSFont *font) {
    NSTextField *field = [NSTextField labelWithString:title];
    field.frame = rect;
    field.font = font;
    [view addSubview:field];
    return field;
}

static void separator(NSView *view, NSRect frame) {
    NSBox *line = [[[NSBox alloc] initWithFrame:frame] autorelease];
    line.boxType = NSBoxSeparator;
    [view addSubview:line];
}

@interface OSSettingsController : NSObject <NSTableViewDataSource,NSTableViewDelegate,NSWindowDelegate,NSTextFieldDelegate> {
    NSArray *pages;
    NSDictionary *text;
    NSMutableDictionary *values, *controls, *previews;
    NSPanel *panel;
    NSView *body;
    NSTableView *sidebar;
    NSInteger current;
    NSFont *bundled, *bundledDrawing;
}
- (char *)run:(NSArray *)items text:(NSDictionary *)labels owner:(NSWindow *)owner font:(NSFont *)font drawingFont:(NSFont *)drawingFont;
@end

@implementation OSSettingsController
- (NSInteger)numberOfRowsInTableView:(NSTableView *)tableView { return pages.count; }
- (NSTableRowView *)tableView:(NSTableView *)tableView rowViewForRow:(NSInteger)row {
    return [[[OSSettingsRow alloc] initWithFrame:NSZeroRect] autorelease];
}
- (NSView *)tableView:(NSTableView *)tableView viewForTableColumn:(NSTableColumn *)column row:(NSInteger)row {
    NSTableCellView *cell = [[[NSTableCellView alloc] initWithFrame:NSMakeRect(0,0,column.width,34)] autorelease];
    NSImageView *icon = [[[NSImageView alloc] initWithFrame:NSMakeRect(8,7,20,20)] autorelease];
    icon.image = [NSImage imageWithSystemSymbolName:pages[row][@"Icon"] accessibilityDescription:nil];
    icon.contentTintColor = NSColor.controlAccentColor;
    [cell addSubview:icon];
    cell.imageView = icon;
    cell.textField = caption(cell,pages[row][@"Title"],NSMakeRect(34,8,128,18),[NSFont systemFontOfSize:13]);
    return cell;
}
- (void)tableViewSelectionDidChange:(NSNotification *)notification {
    if (sidebar.selectedRow < 0) return;
    current = sidebar.selectedRow;
    [self displayPage];
}
- (void)displayPage {
    [panel makeFirstResponder:sidebar];
    for (NSView *view in [[body.subviews copy] autorelease]) [view removeFromSuperview];
    [controls removeAllObjects];
    [previews removeAllObjects];
    NSDictionary *page = pages[current];
    caption(body,page[@"Title"],NSMakeRect(24,23,470,28),[NSFont systemFontOfSize:20 weight:NSFontWeightSemibold]);
    NSArray *rows = page[@"Rows"];
    CGFloat y = 65;
    NSBox *card = [[[NSBox alloc] initWithFrame:NSMakeRect(24,y,484,rows.count*42)] autorelease];
    card.boxType = NSBoxCustom;
    card.titlePosition = NSNoTitle;
    card.cornerRadius = 10;
    card.borderWidth = 1;
    card.borderColor = NSColor.separatorColor;
    card.fillColor = NSColor.controlBackgroundColor;
    [body addSubview:card];
    for (NSDictionary *row in rows) {
        NSString *key = row[@"Key"], *label = row[@"Label"];
        if (row != rows.firstObject) separator(body, NSMakeRect(39,y-1,454,1));
        caption(body,label,NSMakeRect(40,y+12,[row[@"Kind"] isEqual:@"check"] ? 402 : 229,20),[NSFont systemFontOfSize:13]);
        NSControl *control;
        if ([row[@"Kind"] isEqual:@"check"]) {
            NSSwitch *toggle = [[[NSSwitch alloc] initWithFrame:NSZeroRect] autorelease];
            [toggle sizeToFit];
            [toggle setFrameOrigin:NSMakePoint(492-NSWidth(toggle.frame),round(y+21-NSHeight(toggle.frame)/2))];
            toggle.state = [values[key] boolValue] ? NSControlStateValueOn : NSControlStateValueOff;
            control = toggle;
        } else if ([row[@"Kind"] isEqual:@"select"]) {
            NSPopUpButton *menu = [[[NSPopUpButton alloc] initWithFrame:NSMakeRect(277,y+8,218,26) pullsDown:NO] autorelease];
            [menu addItemsWithTitles:row[@"Labels"]];
            NSUInteger index = [row[@"IDs"] indexOfObject:values[key]];
            if (index != NSNotFound) [menu selectItemAtIndex:index];
            control = menu;
        } else {
            NSTextField *input = [[[NSTextField alloc] initWithFrame:NSMakeRect(280,y+9,212,24)] autorelease];
            input.bezelStyle = NSTextFieldRoundedBezel;
            input.placeholderString = text[@"font"];
            input.stringValue = values[key];
            input.delegate = self;
            control = input;
        }
        control.identifier = key;
        control.accessibilityLabel = label;
        control.target = self;
        control.action = @selector(change:);
        controls[key] = control;
        [body addSubview:control];
        y += 42;
    }
    if (controls[@"viewportFont.preset"]) {
        for (NSString *group in @[@"viewportFont",@"drawingFont"]) {
            previews[group] = caption(body,@"",NSMakeRect(28,y+12,475,28),nil);
            y += 36;
        }
    }
    NSTextField *note = [NSTextField wrappingLabelWithString:page[@"Note"]];
    note.frame = NSMakeRect(27,y+14,478,62);
    note.textColor = NSColor.secondaryLabelColor;
    note.font = [NSFont systemFontOfSize:12];
    [body addSubview:note];
    [self refresh];
}
- (void)refresh {
    for (NSDictionary *row in pages[current][@"Rows"]) {
        NSControl *control = controls[row[@"Key"]];
        NSString *requires = row[@"Requires"];
        control.enabled = ![row[@"Disabled"] boolValue] && (!requires.length || [values[requires] isEqual:row[@"When"]]);
    }
    for (NSString *group in previews) {
        NSTextField *sample = previews[group];
        NSString *preset = values[[group stringByAppendingString:@".preset"]];
        NSString *family = @{@"songti":@"Songti SC", @"heiti":@"PingFang SC", @"kaiti":@"Kaiti SC", @"mono":@"Menlo", @"custom":values[[group stringByAppendingString:@".customFamily"]]}[preset];
        NSFont *font = [preset isEqual:@"fangsong"] ? ([group isEqual:@"drawingFont"] ? bundledDrawing : bundled) : [NSFont systemFontOfSize:16];
        if (family) font = [NSFont fontWithName:[family componentsSeparatedByString:@","].firstObject size:16];
        sample.font = font ?: [NSFont systemFontOfSize:13];
        sample.textColor = font ? NSColor.labelColor : NSColor.secondaryLabelColor;
        sample.stringValue = !font ? text[@"fallback"] : [group isEqual:@"viewportFont"] ? text[@"viewport"] : text[@"drawing"];
    }
}
- (void)controlTextDidChange:(NSNotification *)note { [self change:note.object]; }
- (void)change:(NSControl *)control {
    NSString *key = control.identifier;
    for (NSDictionary *row in pages[current][@"Rows"]) {
        if (![key isEqual:row[@"Key"]]) continue;
        if ([control isKindOfClass:NSSwitch.class]) values[key] = [(NSSwitch *)control state] ? @"true" : @"false";
        else if ([control isKindOfClass:NSPopUpButton.class]) values[key] = row[@"IDs"][[(NSPopUpButton *)control indexOfSelectedItem]];
        else values[key] = control.stringValue;
    }
    [self refresh];
}
- (void)reset:(NSButton *)sender {
    for (NSDictionary *page in pages) {
        if (sender.tag == 0 && page != pages[current]) continue;
        for (NSDictionary *row in page[@"Rows"]) values[row[@"Key"]] = row[@"Reset"];
    }
    [self displayPage];
}
- (void)finish:(NSButton *)sender { [NSApp stopModalWithCode:sender.tag == 3 ? NSModalResponseOK : NSModalResponseCancel]; }
- (BOOL)windowShouldClose:(NSWindow *)sender { [NSApp stopModalWithCode:NSModalResponseCancel]; return NO; }
- (char *)run:(NSArray *)items text:(NSDictionary *)labels owner:(NSWindow *)owner font:(NSFont *)font drawingFont:(NSFont *)drawingFont {
    pages = items;
    text = labels;
    bundled = font;
    bundledDrawing = drawingFont;
    values = [NSMutableDictionary dictionary];
    controls = [NSMutableDictionary dictionary];
    previews = [NSMutableDictionary dictionary];
    for (NSDictionary *page in pages) for (NSDictionary *row in page[@"Rows"]) values[row[@"Key"]] = row[@"Value"];
    panel = [[[NSPanel alloc] initWithContentRect:NSMakeRect(0,0,716,496) styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskClosable backing:NSBackingStoreBuffered defer:NO] autorelease];
    panel.title = text[@"title"];
    panel.delegate = self;
    panel.releasedWhenClosed = NO;
    panel.becomesKeyOnlyIfNeeded = NO;
    NSView *root = [[[OSSettingsView alloc] initWithFrame:NSMakeRect(0,0,716,496)] autorelease];
    panel.contentView = root;
    NSVisualEffectView *source = [[[NSVisualEffectView alloc] initWithFrame:NSMakeRect(0,0,184,496)] autorelease];
    source.material = NSVisualEffectMaterialSidebar;
    NSWorkspace *workspace = NSWorkspace.sharedWorkspace;
    BOOL blur = [values[@"windowBlur"] boolValue] && !workspace.accessibilityDisplayShouldReduceTransparency && !workspace.accessibilityDisplayShouldIncreaseContrast;
    source.blendingMode = blur ? NSVisualEffectBlendingModeBehindWindow : NSVisualEffectBlendingModeWithinWindow;
    [root addSubview:source];
    sidebar = [[[NSTableView alloc] initWithFrame:NSMakeRect(0,0,184,480)] autorelease];
    sidebar.headerView = nil;
    sidebar.rowHeight = 34;
    sidebar.intercellSpacing = NSMakeSize(0,3);
    sidebar.backgroundColor = NSColor.clearColor;
    if (@available(macOS 11.0, *)) sidebar.style = NSTableViewStyleInset;
    sidebar.allowsEmptySelection = NO;
    NSTableColumn *col = [[[NSTableColumn alloc] initWithIdentifier:@"category"] autorelease];
    col.width = 164;
    [sidebar addTableColumn:col];
    sidebar.dataSource = self;
    sidebar.delegate = self;
    NSScrollView *scroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(0,0,184,480)] autorelease];
    scroll.drawsBackground = NO;
    scroll.documentView = sidebar;
    [source addSubview:scroll];
    separator(root, NSMakeRect(183,0,1,496));
    body = [[[OSSettingsView alloc] initWithFrame:NSMakeRect(184,0,532,435)] autorelease];
    [root addSubview:body];
    separator(root,NSMakeRect(184,435,532,1));
    NSArray *actions = text[@"actions"];
    CGFloat positions[] = {200,322,498,606};
    for (NSInteger i=0; i<4; i++) {
        NSButton *button = [NSButton buttonWithTitle:actions[i] target:self action:i<2 ? @selector(reset:) : @selector(finish:)];
        button.frame = NSMakeRect(positions[i],449,i<2 ? 118 : 100,32);
        button.tag = i;
        if (i == 2) button.keyEquivalent = @"\e";
        if (i == 3) button.keyEquivalent = @"\r";
        [root addSubview:button];
    }
    [sidebar reloadData];
    [sidebar selectRowIndexes:[NSIndexSet indexSetWithIndex:0] byExtendingSelection:NO];
    if (!controls.count) [self displayPage];
    [panel setFrameOrigin:NSMakePoint(NSMidX(owner.frame)-358,NSMidY(owner.frame)-260)];
    NSModalResponse response = [NSApp runModalForWindow:panel];
    [panel orderOut:nil];
    panel.delegate = nil;
    if (response != NSModalResponseOK) return NULL;
    NSData *data = [NSJSONSerialization dataWithJSONObject:values options:0 error:nil];
    return data ? strndup(data.bytes,data.length) : NULL;
}
@end

static NSFont *openSolidPreviewFont(const void *font, size_t size) {
    NSData *bytes = [NSData dataWithBytes:font length:size];
    CTFontDescriptorRef descriptor = CTFontManagerCreateFontDescriptorFromData((CFDataRef)bytes);
    if (!descriptor) return nil;
    NSFont *preview = (NSFont *)CTFontCreateWithFontDescriptor(descriptor,16,NULL);
    CFRelease(descriptor);
    return preview;
}

char *openSolidSettings(uintptr_t owner, const char *json, const void *font, size_t size, const void *drawingFont, size_t drawingSize) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:json length:strlen(json)];
        NSDictionary *settings = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        NSArray *pages = settings[@"pages"];
        if (!owner || !pages.count) return NULL;
        static NSFont *preview, *drawingPreview;
        static dispatch_once_t once;
        dispatch_once(&once, ^{
            preview = openSolidPreviewFont(font, size);
            drawingPreview = openSolidPreviewFont(drawingFont, drawingSize);
        });
        OSSettingsController *dialog = [[[OSSettingsController alloc] init] autorelease];
        return [dialog run:pages text:settings[@"text"] owner:(NSWindow *)owner font:preview drawingFont:drawingPreview];
    }
}
