#if defined(__APPLE__)

#import <Cocoa/Cocoa.h>
#include <stdlib.h>
#include <string.h>

extern void goOnOpenBrowserClicked(void);
extern char *goOnMoveDatabase(const char *path, char **err_out);
extern char *goOnOpenDatabase(const char *path, char **err_out);

@interface KvittoburkenLauncherDelegate : NSObject <NSApplicationDelegate, NSWindowDelegate>
@property (nonatomic, assign) NSTextField *pathField;
@property (nonatomic, assign) NSTextField *statusField;
@property (nonatomic, retain) NSString *currentDBPath;
@end

@implementation KvittoburkenLauncherDelegate
- (void)dealloc {
    [_currentDBPath release];
    [super dealloc];
}

- (void)onOpenClicked:(id)sender {
    (void)sender;
    goOnOpenBrowserClicked();
}

- (void)showError:(NSString *)message {
    NSAlert *alert = [[NSAlert alloc] init];
    [alert setAlertStyle:NSAlertStyleCritical];
    [alert setMessageText:@"Kvittoburken"];
    [alert setInformativeText:message ? message : @"Ett okänt fel uppstod."];
    [alert addButtonWithTitle:@"OK"];
    [alert runModal];
    [alert release];
}

- (void)onMoveClicked:(id)sender {
    (void)sender;
    NSSavePanel *panel = [NSSavePanel savePanel];
    [panel setTitle:@"Flytta eller byt namn på databas"];
    [panel setPrompt:@"Flytta"];
    if (self.currentDBPath && [self.currentDBPath length] > 0) {
        NSString *dir = [self.currentDBPath stringByDeletingLastPathComponent];
        NSString *name = [self.currentDBPath lastPathComponent];
        if ([dir length] > 0) {
            [panel setDirectoryURL:[NSURL fileURLWithPath:dir isDirectory:YES]];
        }
        if ([name length] > 0) {
            [panel setNameFieldStringValue:name];
        }
    }

    if ([panel runModal] == NSModalResponseOK && [panel URL]) {
        const char *chosen = [[[panel URL] path] UTF8String];
        char *errMsg = NULL;
        char *updated = goOnMoveDatabase(chosen, &errMsg);
        if (updated) {
            NSString *newPath = [NSString stringWithUTF8String:updated];
            self.currentDBPath = newPath;
            [self.pathField setStringValue:newPath];
            [self.pathField setToolTip:newPath];
            [self.statusField setStringValue:@"Databasen flyttad. Ladda om fliken i webbläsaren vid behov."];
            free(updated);
        } else {
            NSString *msg = errMsg ? [NSString stringWithUTF8String:errMsg] : @"Kunde inte flytta databasen.";
            [self showError:msg];
            free(errMsg);
        }
    }
}

- (void)onSwitchClicked:(id)sender {
    (void)sender;
    NSOpenPanel *panel = [NSOpenPanel openPanel];
    [panel setTitle:@"Öppna befintlig databas"];
    [panel setPrompt:@"Öppna"];
    [panel setCanChooseFiles:YES];
    [panel setCanChooseDirectories:NO];
    [panel setAllowsMultipleSelection:NO];
    if (self.currentDBPath && [self.currentDBPath length] > 0) {
        NSString *dir = [self.currentDBPath stringByDeletingLastPathComponent];
        if ([dir length] > 0) {
            [panel setDirectoryURL:[NSURL fileURLWithPath:dir isDirectory:YES]];
        }
    }

    if ([panel runModal] == NSModalResponseOK && [[panel URLs] count] > 0) {
        const char *chosen = [[[[panel URLs] objectAtIndex:0] path] UTF8String];
        char *errMsg = NULL;
        char *updated = goOnOpenDatabase(chosen, &errMsg);
        if (updated) {
            NSString *newPath = [NSString stringWithUTF8String:updated];
            self.currentDBPath = newPath;
            [self.pathField setStringValue:newPath];
            [self.pathField setToolTip:newPath];
            [self.statusField setStringValue:@"Databasen bytt. Ladda om fliken i webbläsaren vid behov."];
            free(updated);
        } else {
            NSString *msg = errMsg ? [NSString stringWithUTF8String:errMsg] : @"Kunde inte öppna vald databas.";
            [self showError:msg];
            free(errMsg);
        }
    }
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

void show_cocoa_error(const char *msg) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
        NSAlert *alert = [[NSAlert alloc] init];
        [alert setAlertStyle:NSAlertStyleCritical];
        [alert setMessageText:@"Kvittoburken"];
        [alert setInformativeText:msg ? [NSString stringWithUTF8String:msg] : @"Ett fel uppstod."];
        [alert addButtonWithTitle:@"OK"];
        [alert runModal];
        [alert release];
    }
}

int prompt_cocoa_missing_db(const char *missing_path, const char *default_path, char **chosen_path_out) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
        [NSApp activateIgnoringOtherApps:YES];

        if (chosen_path_out) {
            *chosen_path_out = NULL;
        }

        NSString *missingStr = missing_path ? [NSString stringWithUTF8String:missing_path] : @"";
        NSString *defaultStr = default_path ? [NSString stringWithUTF8String:default_path] : @"";

        for (;;) {
            NSAlert *alert = [[NSAlert alloc] init];
            [alert setAlertStyle:NSAlertStyleWarning];
            [alert setMessageText:@"Databas saknas"];
            [alert setInformativeText:[NSString stringWithFormat:@"Databasfilen kunde inte hittas:\n%@\n\nVill du leta upp den flyttade filen eller skapa en ny databas på standardplatsen?\n(%@)", missingStr, defaultStr]];
            [alert addButtonWithTitle:@"Välj befintlig…"];
            [alert addButtonWithTitle:@"Skapa ny"];
            [alert addButtonWithTitle:@"Avsluta"];
            NSModalResponse resp = [alert runModal];
            [alert release];

            if (resp == NSAlertSecondButtonReturn) {
                return 2;
            }
            if (resp != NSAlertFirstButtonReturn) {
                return 0;
            }

            NSOpenPanel *panel = [NSOpenPanel openPanel];
            [panel setTitle:@"Välj befintlig databas"];
            [panel setPrompt:@"Öppna"];
            [panel setCanChooseFiles:YES];
            [panel setCanChooseDirectories:NO];
            [panel setAllowsMultipleSelection:NO];
            NSString *dir = [missingStr stringByDeletingLastPathComponent];
            if ([dir length] > 0 && [[NSFileManager defaultManager] fileExistsAtPath:dir]) {
                [panel setDirectoryURL:[NSURL fileURLWithPath:dir isDirectory:YES]];
            }
            if ([panel runModal] == NSModalResponseOK && [[panel URLs] count] > 0) {
                const char *chosen = [[[[panel URLs] objectAtIndex:0] path] UTF8String];
                if (chosen_path_out && chosen) {
                    *chosen_path_out = strdup(chosen);
                }
                return 1;
            }
        }
    }
}

void run_cocoa_launcher(
    const char *title,
    const char *heading,
    const char *db_path,
    const char *open_label,
    const char *move_label,
    const char *switch_label,
    const char *quit_label
) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];

        KvittoburkenLauncherDelegate *delegate = [[KvittoburkenLauncherDelegate alloc] init];
        delegate.currentDBPath = db_path ? [NSString stringWithUTF8String:db_path] : @"";
        [NSApp setDelegate:delegate];

        NSRect frame = NSMakeRect(0, 0, 460, 220);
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
        [headingField setFrame:NSMakeRect(20, 174, 420, 22)];
        [content addSubview:headingField];

        NSTextField *pathField = [NSTextField labelWithString:delegate.currentDBPath];
        [pathField setFont:[NSFont systemFontOfSize:11]];
        [pathField setTextColor:[NSColor secondaryLabelColor]];
        [pathField setLineBreakMode:NSLineBreakByTruncatingMiddle];
        [pathField setToolTip:delegate.currentDBPath];
        [pathField setSelectable:YES];
        [pathField setFrame:NSMakeRect(20, 146, 420, 20)];
        [content addSubview:pathField];
        delegate.pathField = pathField;

        NSButton *moveBtn = [NSButton buttonWithTitle:[NSString stringWithUTF8String:move_label ? move_label : "Flytta…"]
                                               target:delegate
                                               action:@selector(onMoveClicked:)];
        [moveBtn setFrame:NSMakeRect(20, 108, 100, 28)];
        [content addSubview:moveBtn];

        NSButton *switchBtn = [NSButton buttonWithTitle:[NSString stringWithUTF8String:switch_label ? switch_label : "Öppna annan…"]
                                                 target:delegate
                                                 action:@selector(onSwitchClicked:)];
        [switchBtn setFrame:NSMakeRect(130, 108, 130, 28)];
        [content addSubview:switchBtn];

        NSTextField *statusField = [NSTextField labelWithString:@""];
        [statusField setFont:[NSFont systemFontOfSize:11]];
        [statusField setTextColor:[NSColor secondaryLabelColor]];
        [statusField setFrame:NSMakeRect(20, 78, 420, 20)];
        [content addSubview:statusField];
        delegate.statusField = statusField;

        NSButton *quitBtn = [NSButton buttonWithTitle:[NSString stringWithUTF8String:quit_label]
                                               target:delegate
                                               action:@selector(onQuitClicked:)];
        [quitBtn setFrame:NSMakeRect(20, 20, 100, 32)];
        [content addSubview:quitBtn];

        NSButton *openBtn = [NSButton buttonWithTitle:[NSString stringWithUTF8String:open_label]
                                               target:delegate
                                               action:@selector(onOpenClicked:)];
        [openBtn setKeyEquivalent:@"\r"];
        [openBtn setFrame:NSMakeRect(270, 20, 170, 32)];
        [content addSubview:openBtn];

        [window makeKeyAndOrderFront:nil];
        [NSApp activateIgnoringOtherApps:YES];
        [NSApp run];
    }
}

#endif
