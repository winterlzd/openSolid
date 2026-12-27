//go:build darwin && cgo

#import <AppKit/AppKit.h>

extern void openSolidHomeAction(uintptr_t token, const char *action, long index);

static NSImage *HomeSymbol(NSString *name, CGFloat size) {
    NSImage *image = [NSImage imageWithSystemSymbolName:name accessibilityDescription:nil];
    return [image imageWithSymbolConfiguration:[NSImageSymbolConfiguration configurationWithPointSize:size weight:NSFontWeightRegular]];
}

static NSTextField *HomeLabel(NSView *parent, CGFloat size, NSFontWeight weight, NSColor *color) {
    NSTextField *label = [NSTextField labelWithString:@""];
    label.font = [NSFont systemFontOfSize:size weight:weight];
    label.textColor = color;
    label.lineBreakMode = NSLineBreakByTruncatingMiddle;
    [parent addSubview:label];
    return label;
}

static NSBox *HomeDivider(NSView *parent) {
    NSBox *line = [[[NSBox alloc] init] autorelease];
    line.boxType = NSBoxSeparator;
    [parent addSubview:line];
    return line;
}

// Flexible push buttons become capsules on newer macOS releases. Keep
// AppKit's title, symbol, tracking and keyboard handling with a 10 pt bezel.
@interface OSHomeActionButton : NSButton
@end
@implementation OSHomeActionButton
- (NSBezierPath *)outline {
    return [NSBezierPath bezierPathWithRoundedRect:NSInsetRect(self.bounds,0.5,0.5) xRadius:10 yRadius:10];
}
- (void)drawRect:(NSRect)dirtyRect {
    NSBezierPath *outline = [self outline];
    BOOL accent = self.tag == 3 && self.enabled;
    NSColor *tint = accent ? NSColor.controlAccentColor : NSColor.labelColor;
    [[tint colorWithAlphaComponent:self.highlighted ? 0.18 : accent ? 0.09 : 0.045] setFill];
    [outline fill];
    [(accent ? [tint colorWithAlphaComponent:0.4] : NSColor.separatorColor) setStroke];
    [outline stroke];
    [super drawRect:dirtyRect];
}
- (void)drawFocusRingMask { [[self outline] fill]; }
@end

// Keep the original one-click actions, with Return for keyboard navigation.
@interface OSHomeTable : NSTableView
@end
@implementation OSHomeTable
- (void)keyDown:(NSEvent *)event {
    if ((event.keyCode == 36 || event.keyCode == 76) && self.selectedRow >= 0) {
        [self sendAction:self.action to:self.target];
    } else {
        [super keyDown:event];
    }
}
@end

@interface OSHomeWindow : NSWindow <NSWindowDelegate, NSTableViewDataSource, NSTableViewDelegate, NSSearchFieldDelegate> {
    uintptr_t token;
    NSDictionary *model;
    NSArray *filtered;
    NSImageView *logo;
    NSTextField *name, *newTitle, *documents, *folderTitle, *resources, *empty, *noFolders, *problem;
    NSBox *brandDivider, *headerDivider, *footerDivider, *resourceDivider;
    NSButton *actions[4], *settings, *closeHome, *github, *viewAll;
    NSSegmentedControl *mode;
    NSSearchField *search;
    NSTableView *table, *folders;
}
- (instancetype)initWithToken:(uintptr_t)value;
- (void)update:(NSDictionary *)data;
- (void)dispose;
@end

@implementation OSHomeWindow
- (NSTableView *)makeList:(BOOL)files {
    NSScrollView *scroll = [[[NSScrollView alloc] init] autorelease];
    scroll.hasVerticalScroller = YES;
    scroll.autohidesScrollers = YES;
    scroll.drawsBackground = files;
    scroll.borderType = files ? NSBezelBorder : NSNoBorder;
    NSTableView *list = [[[OSHomeTable alloc] init] autorelease];
    list.headerView = nil;
    list.backgroundColor = files ? NSColor.controlBackgroundColor : NSColor.clearColor;
    list.style = files ? NSTableViewStyleInset : NSTableViewStylePlain;
    list.rowHeight = files ? 44 : 25;
    list.columnAutoresizingStyle = NSTableViewLastColumnOnlyAutoresizingStyle;
    NSTableColumn *column = [[[NSTableColumn alloc] initWithIdentifier:files ? @"file" : @"folder"] autorelease];
    [list addTableColumn:column];
    list.delegate = self;
    list.dataSource = self;
    list.target = self;
    list.action = @selector(openRow:);
    scroll.documentView = list;
    [self.contentView addSubview:scroll];
    return list;
}

- (instancetype)initWithToken:(uintptr_t)value {
    self = [super initWithContentRect:NSMakeRect(0,0,854,624)
        styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
        backing:NSBackingStoreBuffered defer:NO];
    if (!self) return nil;
    token = value;
    self.releasedWhenClosed = NO;
    self.titleVisibility = NSWindowTitleHidden;
    self.titlebarAppearsTransparent = YES;
    self.movableByWindowBackground = YES;
    self.tabbingMode = NSWindowTabbingModeDisallowed;
    self.contentMinSize = NSMakeSize(720,520);
    self.collectionBehavior = NSWindowCollectionBehaviorFullScreenAuxiliary;
    [self center];

    NSView *root = self.contentView;
    logo = [NSImageView imageViewWithImage:NSApp.applicationIconImage];
    logo.imageScaling = NSImageScaleProportionallyUpOrDown;
    [root addSubview:logo];
    name = HomeLabel(root,20,NSFontWeightBold,NSColor.labelColor);
    name.stringValue = @"openSolid";
    brandDivider = HomeDivider(root);
    mode = [NSSegmentedControl segmentedControlWithLabels:@[@"",@""] trackingMode:NSSegmentSwitchTrackingSelectOne target:self action:@selector(changeList:)];
    mode.segmentDistribution = NSSegmentDistributionFillEqually;
    [root addSubview:mode];
    settings = [NSButton buttonWithImage:HomeSymbol(@"gearshape",16) target:self action:@selector(settings:)];
    closeHome = [NSButton buttonWithImage:HomeSymbol(@"xmark",14) target:self action:@selector(performClose:)];
    settings.bordered = closeHome.bordered = NO;
    [root addSubview:settings];
    [root addSubview:closeHome];
    headerDivider = HomeDivider(root);

    newTitle = HomeLabel(root,13,NSFontWeightSemibold,NSColor.labelColor);
    NSArray *icons = @[@"cube", @"square.3.layers.3d", @"doc.richtext", @"folder"];
    for (NSInteger i = 0; i < 4; i++) {
        NSButton *button = [OSHomeActionButton buttonWithTitle:@"" image:HomeSymbol(icons[i],21) target:self action:@selector(createOrOpen:)];
        button.controlSize = NSControlSizeLarge;
        button.bordered = NO;
        button.contentTintColor = i == 3 ? NSColor.controlAccentColor : NSColor.labelColor;
        button.font = [NSFont systemFontOfSize:14 weight:NSFontWeightSemibold];
        button.imagePosition = NSImageLeading;
        button.imageHugsTitle = YES;
        button.tag = i;
        [root addSubview:button];
        actions[i] = button;
    }
    documents = HomeLabel(root,13,NSFontWeightSemibold,NSColor.labelColor);
    viewAll = [NSButton buttonWithTitle:@"" target:self action:@selector(changeList:)];
    viewAll.bordered = NO;
    viewAll.alignment = NSTextAlignmentRight;
    viewAll.contentTintColor = NSColor.linkColor;
    [root addSubview:viewAll];
    search = [[[NSSearchField alloc] init] autorelease];
    search.delegate = self;
    [root addSubview:search];
    table = [self makeList:YES];
    empty = HomeLabel(root,13,NSFontWeightRegular,NSColor.secondaryLabelColor);
    empty.alignment = NSTextAlignmentCenter;

    footerDivider = HomeDivider(root);
    folderTitle = HomeLabel(root,13,NSFontWeightSemibold,NSColor.labelColor);
    folders = [self makeList:NO];
    noFolders = HomeLabel(root,12,NSFontWeightRegular,NSColor.secondaryLabelColor);
    resourceDivider = HomeDivider(root);
    resources = HomeLabel(root,13,NSFontWeightSemibold,NSColor.labelColor);
    github = [NSButton buttonWithTitle:@"openSolid  ·  GitHub" image:HomeSymbol(@"arrow.up.right",11) target:self action:@selector(github:)];
    github.imagePosition = NSImageTrailing;
    github.imageHugsTitle = YES;
    github.bordered = NO;
    github.alignment = NSTextAlignmentLeft;
    github.contentTintColor = NSColor.linkColor;
    [root addSubview:github];
    problem = HomeLabel(root,12,NSFontWeightRegular,NSColor.systemRedColor);
    self.initialFirstResponder = table;
    self.delegate = self;
    return self;
}

// The header and footer stay fixed. The four actions share the available
// width and the document list takes the remaining height in either mode.
- (void)layoutHome {
    CGFloat w = NSWidth(self.contentView.bounds), h = NSHeight(self.contentView.bounds);
    CGFloat margin = 26, width = w-2*margin, right = w-margin;
    BOOL recent = mode.selectedSegment == 1;
    logo.frame = NSMakeRect(margin,h-49,34,34);
    name.frame = NSMakeRect(66,h-46,112,28);
    brandDivider.frame = NSMakeRect(182,h-42,1,20);
    mode.frame = NSMakeRect(196,h-47,144,30);
    settings.frame = NSMakeRect(right-68,h-47,30,30);
    closeHome.frame = NSMakeRect(right-30,h-47,30,30);
    headerDivider.frame = NSMakeRect(margin,h-63,width,1);

    newTitle.hidden = recent;
    newTitle.frame = NSMakeRect(margin,h-94,width,20);
    CGFloat buttonWidth = (width-36)/4;
    for (NSInteger i = 0; i < 4; i++) {
        actions[i].hidden = recent;
        actions[i].frame = NSMakeRect(margin+i*(buttonWidth+12),h-172,buttonWidth,65);
    }
    CGFloat heading = h-(recent ? 103 : 208);
    documents.frame = NSMakeRect(margin,heading,width-250,20);
    documents.stringValue = [model[@"recovery"] boolValue] ? model[@"recover"] : model[@"documents"];
    viewAll.hidden = recent;
    viewAll.frame = NSMakeRect(right-128,heading-2,128,24);
    search.hidden = !recent;
    search.frame = NSMakeRect(right-230,heading-3,230,26);
    CGFloat bottom = recent ? 30 : 136;
    NSRect list = NSMakeRect(margin,bottom,width,heading-15-bottom);
    table.enclosingScrollView.frame = list;
    [table sizeLastColumnToFit];
    empty.frame = NSMakeRect(margin,NSMidY(list)-10,width,20);

    footerDivider.hidden = folderTitle.hidden = folders.enclosingScrollView.hidden = recent;
    resourceDivider.hidden = resources.hidden = github.hidden = recent;
    noFolders.hidden = recent || [model[@"folders"] count] > 0;
    footerDivider.frame = NSMakeRect(margin,122,width,1);
    CGFloat split = right-242;
    folderTitle.frame = NSMakeRect(margin,77,split-margin-16,20);
    folders.enclosingScrollView.frame = NSMakeRect(margin,20,split-margin-18,54);
    [folders sizeLastColumnToFit];
    noFolders.frame = NSMakeRect(margin+6,47,split-margin-24,20);
    resourceDivider.frame = NSMakeRect(split,24,1,80);
    resources.frame = NSMakeRect(split+22,77,220,20);
    github.frame = NSMakeRect(split+22,43,158,28);
    problem.frame = NSMakeRect(margin,2,width,18);
}
- (void)windowDidResize:(NSNotification *)note { [self layoutHome]; }

- (void)filterRows {
    NSString *query = [search.stringValue stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    NSMutableArray *rows = [NSMutableArray array];
    for (NSDictionary *row in model[@"rows"]) {
        if (!query.length || [row[@"title"] localizedStandardContainsString:query] || [row[@"path"] localizedStandardContainsString:query])
            [rows addObject:row];
    }
    [filtered release];
    filtered = [rows copy];
    [table reloadData];
    [table deselectAll:nil];
    empty.hidden = filtered.count > 0;
    empty.stringValue = query.length ? model[@"noMatch"] : [model[@"recovery"] boolValue] ? model[@"noRecovery"] : model[@"empty"];
}
- (void)update:(NSDictionary *)data {
    BOOL reset = !self.visible || ![model[@"recovery"] isEqual:data[@"recovery"]];
    [model release];
    model = [data retain];
    self.title = model[@"title"];
    BOOL enabled = ![model[@"busy"] boolValue];
    newTitle.stringValue = model[@"new"];
    for (NSInteger i = 0; i < 4; i++) {
        actions[i].title = model[@"actions"][i];
        actions[i].enabled = enabled;
    }
    folderTitle.stringValue = model[@"folder"];
    resources.stringValue = model[@"resources"];
    noFolders.stringValue = model[@"noFolders"];
    viewAll.title = model[@"all"];
    settings.toolTip = model[@"settings"];
    closeHome.toolTip = model[@"close"];
    [settings setAccessibilityLabel:settings.toolTip];
    [closeHome setAccessibilityLabel:closeHome.toolTip];
    github.toolTip = model[@"github"];
    [mode setLabel:model[@"home"] forSegment:0];
    [mode setLabel:model[@"recent"] forSegment:1];
    mode.enabled = settings.enabled = table.enabled = folders.enabled = viewAll.enabled = enabled;
    search.placeholderString = model[@"search"];
    if (reset) {
        mode.selectedSegment = [model[@"recovery"] boolValue] ? 1 : 0;
        search.stringValue = @"";
    }
    problem.stringValue = model[@"error"];
    problem.toolTip = problem.stringValue;
    [self layoutHome];
    [folders reloadData];
    [self filterRows];
}
- (NSInteger)numberOfRowsInTableView:(NSTableView *)view {
    return view == folders ? [model[@"folders"] count] : filtered.count;
}
- (NSView *)tableView:(NSTableView *)view viewForTableColumn:(NSTableColumn *)column row:(NSInteger)index {
    CGFloat width = column.width;
    NSTableCellView *cell = [[[NSTableCellView alloc] initWithFrame:NSMakeRect(0,0,width,view.rowHeight)] autorelease];
    if (view == folders) {
        NSString *dir = model[@"folders"][index];
        NSImageView *icon = [NSImageView imageViewWithImage:HomeSymbol(@"folder.fill",14)];
        icon.frame = NSMakeRect(4,2,20,20);
        icon.contentTintColor = NSColor.controlAccentColor;
        [cell addSubview:icon];
        NSTextField *label = HomeLabel(cell,12,NSFontWeightMedium,NSColor.labelColor);
        label.stringValue = dir.lastPathComponent;
        CGFloat length = MIN(width/2,ceil(label.intrinsicContentSize.width)+6);
        label.frame = NSMakeRect(29,3,length,18);
        NSTextField *path = HomeLabel(cell,12,NSFontWeightRegular,NSColor.secondaryLabelColor);
        path.stringValue = dir.stringByDeletingLastPathComponent;
        path.frame = NSMakeRect(36+length,3,width-40-length,18);
        path.autoresizingMask = NSViewWidthSizable;
        cell.toolTip = dir;
        return cell;
    }
    NSDictionary *row = filtered[index];
    NSString *symbol = [row[@"kind"] isEqual:@"assembly"] ? @"square.3.layers.3d" : [row[@"kind"] isEqual:@"drawing"] ? @"doc.richtext" : @"cube";
    NSImageView *icon = [NSImageView imageViewWithImage:HomeSymbol(symbol,19)];
    icon.frame = NSMakeRect(4,7,30,30);
    icon.contentTintColor = NSColor.controlAccentColor;
    [cell addSubview:icon];
    NSTextField *date = HomeLabel(cell,11,NSFontWeightRegular,NSColor.secondaryLabelColor);
    date.stringValue = row[@"date"];
    CGFloat end = width-ceil(date.intrinsicContentSize.width)-8;
    date.frame = NSMakeRect(end,13,width-end,17);
    date.autoresizingMask = NSViewMinXMargin;
    if ([row[@"badge"] length]) {
        NSTextField *badge = HomeLabel(cell,11,NSFontWeightSemibold,NSColor.systemOrangeColor);
        badge.stringValue = row[@"badge"];
        CGFloat length = ceil(badge.intrinsicContentSize.width)+6;
        end -= length+10;
        badge.frame = NSMakeRect(end,13,length,17);
        badge.autoresizingMask = NSViewMinXMargin;
    }
    NSTextField *title = HomeLabel(cell,13,NSFontWeightMedium,NSColor.labelColor);
    title.stringValue = row[@"title"];
    title.frame = NSMakeRect(40,21,end-50,19);
    title.autoresizingMask = NSViewWidthSizable;
    NSTextField *path = HomeLabel(cell,11,NSFontWeightRegular,NSColor.secondaryLabelColor);
    path.stringValue = row[@"path"];
    path.frame = NSMakeRect(40,4,end-50,17);
    path.autoresizingMask = NSViewWidthSizable;
    cell.toolTip = [NSString stringWithFormat:@"%@\n%@",row[@"title"],row[@"path"]];
    return cell;
}
- (void)controlTextDidChange:(NSNotification *)note { [self filterRows]; }
- (void)changeList:(id)sender {
    if (sender == viewAll) mode.selectedSegment = 1;
    if ([model[@"recovery"] boolValue] && mode.selectedSegment == 0) {
        openSolidHomeAction(token,"home",0);
        return;
    }
    search.stringValue = @"";
    [self layoutHome];
    [self filterRows];
    [self makeFirstResponder:search.hidden ? table : search];
}
- (void)settings:(id)sender { openSolidHomeAction(token,"settings",0); }
- (void)github:(id)sender { openSolidHomeAction(token,"github",0); }
- (void)createOrOpen:(NSButton *)sender {
    const char *commands[] = {"part","assembly","drawing","open"};
    openSolidHomeAction(token,commands[sender.tag],0);
}
- (void)openRow:(NSTableView *)sender {
    NSInteger index = sender.selectedRow;
    if (!sender.enabled || index < 0) return;
    if (sender == folders) openSolidHomeAction(token,"folder",index);
    else if (index < (NSInteger)filtered.count) openSolidHomeAction(token,"document",[filtered[index][@"index"] integerValue]);
}
- (void)close {
    if (token) openSolidHomeAction(token,"close",0);
    [super close];
}
- (void)dispose {
    token = 0;
    self.delegate = nil;
    table.delegate = folders.delegate = nil;
    table.dataSource = folders.dataSource = nil;
    search.delegate = nil;
    [self close];
}
- (void)dealloc {
    [filtered release];
    [model release];
    [super dealloc];
}
@end

uintptr_t openSolidHomeCreate(uintptr_t token) { return (uintptr_t)[[OSHomeWindow alloc] initWithToken:token]; }
void openSolidHomeUpdate(uintptr_t window, const char *json) {
    NSData *data = [NSData dataWithBytes:json length:strlen(json)];
    [(OSHomeWindow *)window update:[NSJSONSerialization JSONObjectWithData:data options:0 error:nil]];
}
void openSolidHomeShow(uintptr_t window) { [(OSHomeWindow *)window makeKeyAndOrderFront:nil]; }
void openSolidHomeHide(uintptr_t window) { [(OSHomeWindow *)window orderOut:nil]; }
void openSolidHomeDestroy(uintptr_t window) {
    [(OSHomeWindow *)window dispose];
    [(OSHomeWindow *)window release];
}
