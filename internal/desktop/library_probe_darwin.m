//go:build darwin && !ios && !server && !release && gul_test_probe

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

// The native acceptance test configures this before its private AppKit
// process opens its first window.
static NSString *gulProbeMarker;
static NSString *gulProbeFrameOrigin;

void gulProbeLibraryMarker(const char *marker) {
    [gulProbeMarker release];
    gulProbeMarker = [[NSString alloc] initWithUTF8String:marker];
}

static WKWebView *containedWebView(NSView *view) {
    if ([view isKindOfClass:[WKWebView class]]) return (WKWebView *)view;
    for (NSView *child in view.subviews) {
        WKWebView *web = containedWebView(child);
        if (web) return web;
    }
    return nil;
}

char *gulProbeLibraryEvaluate(const char *title, const char *script) {
    NSString *windowTitle = [NSString stringWithUTF8String:title];
    NSString *source = [NSString stringWithUTF8String:script];
    dispatch_semaphore_t done = dispatch_semaphore_create(0);
    __block NSString *result = nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        if ([windowTitle isEqual:@"child frame"]) {
            result = [gulProbeFrameOrigin copy];
            dispatch_semaphore_signal(done);
            return;
        }
        for (NSWindow *window in NSApp.windows) {
            if (![window.title isEqual:windowTitle]) continue;
            WKWebView *web = containedWebView(window.contentView);
            if (!web) continue;
            [web evaluateJavaScript:source completionHandler:^(id value, NSError *error) {
                if (!error && [value isKindOfClass:[NSString class]]) result = [value copy];
                dispatch_semaphore_signal(done);
            }];
            return;
        }
        dispatch_semaphore_signal(done);
    });
    long wait = dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 3 * NSEC_PER_SEC));
    if (wait != 0 || !result) return NULL;
    char *copy = strdup(result.UTF8String);
    [result release];
    return copy;
}

@interface GulLibraryProbe : NSObject <WKScriptMessageHandler>
@end

@implementation GulLibraryProbe
- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message {
    if (![message.name isEqual:@"gulProbeMarker"] || message.webView.configuration.userContentController != controller ||
        message.frameInfo.isMainFrame || ![message.body isEqual:@YES]) return;
    NSURL *url = message.frameInfo.request.URL;
    WKSecurityOrigin *origin = message.frameInfo.securityOrigin;
    // Under Branch B opaque sandbox ("allow-scripts allow-forms allow-popups"),
    // WebKit reports an empty securityOrigin while request.URL keeps the proxy path.
    if ([origin.protocol isEqual:@""] && [origin.host isEqual:@""] && origin.port == 0 &&
        [url.scheme isEqual:@"http"] && [url.host isEqual:@"127.0.0.1"] && url.port.integerValue > 0 &&
        ([url.path hasPrefix:@"/r/"] || [url.path hasPrefix:@"/rd/"])) {
        [gulProbeFrameOrigin release];
        gulProbeFrameOrigin = [[NSString alloc] initWithFormat:@"null@%@://%@:%ld%@",
            url.scheme, url.host, (long)url.port.integerValue, url.path];
    }
}
@end

void gulRegisterLibraryProbe(WKUserContentController *scripts) {
    if (gulProbeMarker) [scripts addScriptMessageHandler:[[[GulLibraryProbe alloc] init] autorelease] name:@"gulProbeMarker"];
}

void gulAddLibraryProbeScript(WKUserContentController *scripts) {
    if (gulProbeMarker) {
        NSData *encoded = [NSJSONSerialization dataWithJSONObject:@[gulProbeMarker] options:0 error:NULL];
        NSString *marker = [[[NSString alloc] initWithData:encoded encoding:NSUTF8StringEncoding] autorelease];
        NSString *probe = [NSString stringWithFormat:
            @"if (top!==self && window.origin==='null' && document.body?.innerText.includes(%@[0])) window.webkit.messageHandlers.gulProbeMarker.postMessage(true);", marker];
        [scripts addUserScript:[[[WKUserScript alloc] initWithSource:probe injectionTime:WKUserScriptInjectionTimeAtDocumentEnd forMainFrameOnly:NO] autorelease]];
    }
}
