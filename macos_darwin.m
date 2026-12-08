//go:build darwin && cgo

#import <AppKit/AppKit.h>
#import <LocalAuthentication/LocalAuthentication.h>
#import <Security/Security.h>

int copy_linkedin_article(const char *text, const char *html) {
    @autoreleasepool {
        NSString *plainText = [NSString stringWithUTF8String:text];
        NSString *formatted = [NSString stringWithUTF8String:html];
        if (plainText == nil || formatted == nil) {
            return 0;
        }
        NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
        if (![item setString:plainText forType:NSPasteboardTypeString]) {
            return 0;
        }
        if (formatted.length > 0 && ![item setString:formatted forType:NSPasteboardTypeHTML]) {
            return 0;
        }
        NSPasteboard *pasteboard = [NSPasteboard generalPasteboard];
        [pasteboard clearContents];
        return [pasteboard writeObjects:@[item]];
    }
}

int approve_linkedin_post(const char *name, const char *author, const char *visibility, const char *body) {
    @autoreleasepool {
        LAContext *auth = [[LAContext alloc] init];
        LAPolicy policy = LAPolicyDeviceOwnerAuthenticationWithBiometrics;
        if (![auth canEvaluatePolicy:policy error:NULL] || auth.biometryType != LABiometryTypeTouchID) {
            return 1;
        }
        auth.localizedFallbackTitle = @"";

        NSString *postText = [NSString stringWithUTF8String:body];
        if (postText == nil) {
            return 4;
        }

        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];

        NSAlert *alert = [[NSAlert alloc] init];
        alert.messageText = @"Review LinkedIn post";
        alert.informativeText = [NSString stringWithFormat:@"%@\n%@\nAudience %@",
            [NSString stringWithUTF8String:name],
            [NSString stringWithUTF8String:author],
            [NSString stringWithUTF8String:visibility]];
        [alert addButtonWithTitle:@"Continue to Touch ID"];
        [alert addButtonWithTitle:@"Cancel"];

        NSScrollView *scroll = [[NSScrollView alloc] initWithFrame:NSMakeRect(0, 0, 490, 230)];
        scroll.hasVerticalScroller = YES;
        scroll.borderType = NSBezelBorder;
        NSTextView *text = [[NSTextView alloc] initWithFrame:NSMakeRect(0, 0, 490, 230)];
        text.editable = NO;
        text.richText = NO;
        text.verticallyResizable = YES;
        text.autoresizingMask = NSViewWidthSizable;
        text.maxSize = NSMakeSize(CGFLOAT_MAX, CGFLOAT_MAX);
        text.textContainer.containerSize = NSMakeSize(scroll.contentSize.width, CGFLOAT_MAX);
        text.textContainer.widthTracksTextView = YES;
        text.string = postText;
        text.font = [NSFont systemFontOfSize:13.0];
        scroll.documentView = text;
        alert.accessoryView = scroll;

        [NSApp activateIgnoringOtherApps:YES];
        NSTimer *previewTimeout = [NSTimer timerWithTimeInterval:120 repeats:NO
            block:^(NSTimer *timer __attribute__((unused))) {
                [NSApp stopModalWithCode:NSModalResponseAbort];
            }];
        [[NSRunLoop currentRunLoop] addTimer:previewTimeout forMode:NSModalPanelRunLoopMode];
        NSModalResponse preview = [alert runModal];
        [previewTimeout invalidate];
        if (preview == NSModalResponseAbort) {
            return 3;
        }
        if (preview != NSAlertFirstButtonReturn) {
            return 2;
        }

        dispatch_semaphore_t finished = dispatch_semaphore_create(0);
        __block BOOL approved = NO;
        [auth evaluatePolicy:policy localizedReason:@"publish the LinkedIn post you just reviewed"
                       reply:^(BOOL success, NSError *error __attribute__((unused))) {
            approved = success;
            dispatch_semaphore_signal(finished);
        }];
        if (dispatch_semaphore_wait(finished, dispatch_time(DISPATCH_TIME_NOW, 60 * NSEC_PER_SEC)) != 0) {
            [auth invalidate];
            return 3;
        }
        [auth invalidate];
        return approved ? 0 : 2;
    }
}

static NSDictionary *credentialQuery(const char *account) {
    return @{
        (__bridge id)kSecClass: (__bridge id)kSecClassGenericPassword,
        (__bridge id)kSecAttrService: @"com.github.vennemp.linkedin-cli",
        (__bridge id)kSecAttrAccount: [NSString stringWithUTF8String:account]
    };
}

int write_linkedin_credential(const char *account, const void *data, size_t length) {
    @autoreleasepool {
        NSDictionary *query = credentialQuery(account);
        NSData *value = [NSData dataWithBytes:data length:length];
        NSDictionary *updates = @{(__bridge id)kSecValueData: value};
        OSStatus status = SecItemUpdate((__bridge CFDictionaryRef)query, (__bridge CFDictionaryRef)updates);
        if (status != errSecItemNotFound) {
            return status;
        }
        NSMutableDictionary *item = [query mutableCopy];
        [item addEntriesFromDictionary:updates];
        return SecItemAdd((__bridge CFDictionaryRef)item, NULL);
    }
}

int read_linkedin_credential(const char *account, void **data_out, size_t *length_out) {
    @autoreleasepool {
        NSMutableDictionary *query = [credentialQuery(account) mutableCopy];
        query[(__bridge id)kSecReturnData] = @YES;
        query[(__bridge id)kSecMatchLimit] = (__bridge id)kSecMatchLimitOne;

        CFTypeRef result = NULL;
        OSStatus status = SecItemCopyMatching((__bridge CFDictionaryRef)query, &result);
        if (status != errSecSuccess) {
            return status;
        }
        NSData *data = CFBridgingRelease(result);
        if (data.length == 0 || data.length > 1024 * 1024) {
            return errSecDecode;
        }
        void *buffer = malloc(data.length);
        if (buffer == NULL) {
            return errSecAllocate;
        }
        memcpy(buffer, data.bytes, data.length);
        *data_out = buffer;
        *length_out = data.length;
        return errSecSuccess;
    }
}

int delete_linkedin_credential(const char *account) {
    @autoreleasepool {
        OSStatus status = SecItemDelete((__bridge CFDictionaryRef)credentialQuery(account));
        return status == errSecItemNotFound ? errSecSuccess : status;
    }
}
