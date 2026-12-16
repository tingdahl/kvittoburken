#if defined(__APPLE__)

#import <Cocoa/Cocoa.h>

extern void goOnOpenBrowserClicked(void);

@interface KvittoburkenLauncherDelegate : NSObject <NSApplicationDelegate, NSWindowDelegate>
@end

@implementation KvittoburkenLauncherDelegate
- (void)onOpenClicked:(id)sender {
    (void)sender;
    goOnOpenBrowserClicked();
}

- (void)onQuitClicked:(id)sender {
    (void)sender;
    [NSApp stop:nil];
    [NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined
                                        location:NSZeroPoint
                                   modifierFlags:0
                                       timestamp:0
                                    windowNumber:0
                                         context:nil
                                         subtype:0
                                           data1:0
                                           data2:0]
             atStart:YES];
}

- (void)windowWillClose:(NSNotification *)notification {
    (void)notification;
    [self onQuitClicked:nil];
}

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender {
    (void)sender;
    return YES;
}
@end

void request_cocoa_quit(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp stop:nil];
        [NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined
                                            location:NSZeroPoint
                                       modifierFlags:0
                                           timestamp:0
                                        windowNumber:0
                                             context:nil
                                             subtype:0
                                               data1:0
                                               data2:0]
                 atStart:YES];
    });
}

void run_cocoa_launcher(const char *title, const char *heading, const char *db_path, const char *open_label, const char *quit_label) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];

        KvittoburkenLauncherDelegate *delegate = [[KvittoburkenLauncherDelegate alloc] init];
        [NSApp setDelegate:delegate];

        NSRect frame = NSMakeRect(0, 0, 440, 170);
        NSWindowStyleMask style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable;
        NSWindow *window = [[NSWindow alloc] initWithContentRect:frame
                                                       styleMask:style
                                                         backing:NSBackingStoreBuffered
                                                           defer:NO];
        [window setTitle:[NSString stringWithUTF8String:title]];
        [window center];
        [window setDelegate:delegate];

        NSView *content = [window contentView];

        NSTextField *headingField = [NSTextField labelWithString:[NSString stringWithUTF8String:heading]];
        [headingField setFont:[NSFont boldSystemFontOfSize:13]];
        [headingField setFrame:NSMakeRect(20, 122, 400, 22)];
        [content addSubview:headingField];

        NSTextField *pathField = [NSTextField labelWithString:[NSString stringWithUTF8String:db_path]];
        [pathField setFont:[NSFont systemFontOfSize:11]];
        [pathField setTextColor:[NSColor secondaryLabelColor]];
        [pathField setLineBreakMode:NSLineBreakByTruncatingMiddle];
        [pathField setToolTip:[NSString stringWithUTF8String:db_path]];
        [pathField setSelectable:YES];
        [pathField setFrame:NSMakeRect(20, 92, 400, 20)];
        [content addSubview:pathField];

        NSButton *quitBtn = [NSButton buttonWithTitle:[NSString stringWithUTF8String:quit_label]
                                               target:delegate
                                               action:@selector(onQuitClicked:)];
        [quitBtn setFrame:NSMakeRect(20, 20, 100, 32)];
        [content addSubview:quitBtn];

        NSButton *openBtn = [NSButton buttonWithTitle:[NSString stringWithUTF8String:open_label]
                                               target:delegate
                                               action:@selector(onOpenClicked:)];
        [openBtn setKeyEquivalent:@"\r"];
        [openBtn setFrame:NSMakeRect(250, 20, 170, 32)];
        [content addSubview:openBtn];

        [window makeKeyAndOrderFront:nil];
        [NSApp activateIgnoringOtherApps:YES];
        [NSApp run];
    }
}

#endif
