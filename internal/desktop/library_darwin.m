//go:build darwin && !ios && !server

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>

static NSString *const GulLibraryView = @"/cockpit/library/view";
static NSString *const GulLibraryRoute = @"/cockpit/library/route/";
static NSString *const GulGrant = @"X-Gul-Library-Grant";

#ifdef GUL_TEST_PROBE
void gulRegisterLibraryProbe(WKUserContentController *scripts);
void gulAddLibraryProbeScript(WKUserContentController *scripts);
#endif

static BOOL sameOrigin(NSURL *a, NSURL *b) {
    return a && b && [a.scheme isEqual:b.scheme] && [a.host isEqual:b.host] &&
        ((!a.port && !b.port) || [a.port isEqual:b.port]) && !a.user && !a.password;
}

static BOOL libraryPath(NSURL *url) {
    return [url.path isEqual:GulLibraryView] || [url.path hasPrefix:GulLibraryRoute];
}

static BOOL renderProxyPath(NSURL *url) {
    NSString *path = url.path;
    return [path hasPrefix:@"/r/"] || [path hasPrefix:@"/rd/"] || [path isEqual:@"/__haeryong/loader.js"];
}

static BOOL aboutNestedURL(NSURL *url) {
    NSString *abs = url.absoluteString;
    return [abs isEqual:@"about:blank"] || [abs isEqual:@"about:srcdoc"];
}

static BOOL librarySender(WKFrameInfo *frame, NSURL *origin) {
    WKSecurityOrigin *security = frame.securityOrigin;
    return frame.isMainFrame && sameOrigin(frame.request.URL, origin) &&
        [security.protocol isEqual:origin.scheme] && [security.host isEqual:origin.host] &&
        security.port == origin.port.integerValue;
}

@interface GulLibraryWindow : NSObject <WKScriptMessageHandler, WKNavigationDelegate, WKUIDelegate, NSWindowDelegate>
@property (nonatomic, assign) NSWindow *main;
@property (nonatomic, assign) WKWebView *appView;
@property (nonatomic, strong) NSURL *appOrigin;
@property (nonatomic, strong) NSURL *origin;
@property (nonatomic, strong) NSWindow *window;
@property (nonatomic, strong) WKWebView *view;
@property (nonatomic, copy) NSString *grant;
@property (nonatomic, strong) NSURL *refreshURL;
@property (nonatomic, strong) NSURL *authorizedRequestURL;
@end

@implementation GulLibraryWindow

- (void)dealloc {
    [_view.configuration.userContentController removeScriptMessageHandlerForName:@"gulLibraryShell"];
    [_window release];
    [_view release];
    [_appOrigin release];
    [_origin release];
    [_grant release];
    [_refreshURL release];
    [_authorizedRequestURL release];
    [super dealloc];
}

- (void)present:(NSURL *)url grant:(NSString *)grant {
    if (!self.view) {
        WKWebViewConfiguration *config = [[[WKWebViewConfiguration alloc] init] autorelease];
        config.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
        [config.userContentController addScriptMessageHandler:self name:@"gulLibraryShell"];
#ifdef GUL_TEST_PROBE
        gulRegisterLibraryProbe(config.userContentController);
#endif
        self.view = [[[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 1100, 760) configuration:config] autorelease];
        self.view.navigationDelegate = self;
        self.view.UIDelegate = self;
        self.window = [[[NSWindow alloc] initWithContentRect:self.view.frame
            styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskResizable | NSWindowStyleMaskMiniaturizable
            backing:NSBackingStoreBuffered defer:NO] autorelease];
        self.window.releasedWhenClosed = NO;
        self.window.title = @"Gul Library";
        self.window.delegate = self;
        self.window.contentView = self.view;
        [self.window center];
    }
    self.grant = grant;
    WKUserContentController *scripts = self.view.configuration.userContentController;
    [scripts removeAllUserScripts];
    NSString *source = [NSString stringWithFormat:
        @"if(location.origin==='%@'&&location.pathname==='%@')Object.defineProperty(window,'__GUL_LIBRARY_BOOTSTRAP__',{value:'%@',configurable:true});",
        self.origin.absoluteString, GulLibraryView, grant];
    [scripts addUserScript:[[[WKUserScript alloc] initWithSource:source injectionTime:WKUserScriptInjectionTimeAtDocumentStart forMainFrameOnly:YES] autorelease]];
#ifdef GUL_TEST_PROBE
    gulAddLibraryProbeScript(scripts);
#endif
    [self load:url];
}

- (void)load:(NSURL *)url {
    NSMutableURLRequest *request = [NSMutableURLRequest requestWithURL:url cachePolicy:NSURLRequestReloadIgnoringLocalCacheData timeoutInterval:20];
    [request setValue:self.grant forHTTPHeaderField:GulGrant];
    self.authorizedRequestURL = url;
    [self.view loadRequest:request];
}

- (void)refresh:(NSURL *)url {
    if (self.refreshURL) return;
    self.refreshURL = url;
    [self.appView evaluateJavaScript:@"window.dispatchEvent(new Event('gul-library-refresh'))" completionHandler:nil];
}

- (void)windowWillClose:(NSNotification *)notification {
    WKWebView *view = self.view;
    [view.configuration.userContentController removeScriptMessageHandlerForName:@"gulLibraryShell"];
    [view evaluateJavaScript:@"window.dispatchEvent(new Event('gul-library-close'))" completionHandler:^(id result, NSError *error) {
        [view stopLoading];
    }];
    self.view = nil;
    self.window = nil;
    self.grant = nil;
    self.refreshURL = nil;
    self.authorizedRequestURL = nil;
    [self.main makeKeyAndOrderFront:nil];
}

- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message {
    if ([message.name isEqual:@"gulLibraryShell"] && message.webView == self.view &&
        librarySender(message.frameInfo, self.origin) && [message.frameInfo.request.URL.path isEqual:GulLibraryView]) {
        if ([message.body isEqual:@"refresh"]) [self refresh:self.view.URL];
        if ([message.body isEqual:@"logout"]) {
            [self.appView evaluateJavaScript:@"window.dispatchEvent(new Event('gul-library-logout'))" completionHandler:nil];
            [self.window close];
        }
        return;
    }
    if (![message.name isEqual:@"gulLibraryOpen"] || message.webView != self.appView ||
        !librarySender(message.frameInfo, self.appOrigin) || ![message.body isKindOfClass:[NSDictionary class]]) return;
    NSDictionary *data = message.body;
    if ([data[@"unavailable"] isEqual:@YES] && self.refreshURL) {
        [self.window close];
        return;
    }
    NSString *grant = data[@"grant"];
    if (![grant isKindOfClass:[NSString class]] ||
        [grant rangeOfString:@"^[A-Za-z0-9_-]{43}$" options:NSRegularExpressionSearch].location == NSNotFound ||
        ![self.origin.absoluteString isEqual:data[@"origin"]]) return;
    NSURL *url = self.refreshURL;
    self.refreshURL = nil;
    if (!url && [data[@"path"] isKindOfClass:[NSString class]]) {
        url = [[NSURL URLWithString:data[@"path"] relativeToURL:self.origin] absoluteURL];
    }
    if (!sameOrigin(url, self.origin) || !libraryPath(url)) return;
    [self present:url grant:grant];
}

- (void)webView:(WKWebView *)view decidePolicyForNavigationAction:(WKNavigationAction *)action
    decisionHandler:(void (^)(WKNavigationActionPolicy))decision {
    NSURL *url = action.request.URL;
    if (!action.targetFrame) {
        decision(WKNavigationActionPolicyAllow);
        return;
    }
    if (!action.targetFrame.isMainFrame) {
        if ([action.request valueForHTTPHeaderField:GulGrant] != nil) {
            decision(WKNavigationActionPolicyCancel);
            return;
        }
        BOOL allowedMethod = [action.request.HTTPMethod isEqual:@"GET"] || [action.request.HTTPMethod isEqual:@"HEAD"];
        BOOL allowedRenderer = sameOrigin(url, self.origin) && renderProxyPath(url) && allowedMethod;
        BOOL allowedNested = aboutNestedURL(url) && !sameOrigin(url, self.appOrigin);
        decision((allowedRenderer || allowedNested) ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
        return;
    }
    if (sameOrigin(url, self.origin) && libraryPath(url) && [action.request.HTTPMethod isEqual:@"GET"]) {
        NSString *header = [action.request valueForHTTPHeaderField:GulGrant];
        BOOL requested = [url isEqual:self.authorizedRequestURL] || [header isEqual:self.grant];
        self.authorizedRequestURL = nil;
        if (requested && self.grant) {
            decision(WKNavigationActionPolicyAllow);
        } else {
            decision(WKNavigationActionPolicyCancel);
            if (self.grant) [self load:url];
        }
        return;
    }
    if (sameOrigin(url, self.appOrigin) && action.sourceFrame.isMainFrame) {
        decision(WKNavigationActionPolicyCancel);
        [self.appView loadRequest:[NSURLRequest requestWithURL:url]];
        [self.window close];
        return;
    }
    decision(WKNavigationActionPolicyCancel);
}

- (void)webView:(WKWebView *)view decidePolicyForNavigationResponse:(WKNavigationResponse *)response
    decisionHandler:(void (^)(WKNavigationResponsePolicy))decision {
    if (!response.isForMainFrame) {
        decision(WKNavigationResponsePolicyAllow);
        return;
    }
    NSURL *url = response.response.URL;
    NSInteger status = [(NSHTTPURLResponse *)response.response statusCode];
    if (!sameOrigin(url, self.origin) || !libraryPath(url)) {
        decision(WKNavigationResponsePolicyCancel);
        return;
    }
    if (status == 401) {
        decision(WKNavigationResponsePolicyCancel);
        [self refresh:url];
        return;
    }
    decision(status == 200 ? WKNavigationResponsePolicyAllow : WKNavigationResponsePolicyCancel);
}

- (void)webView:(WKWebView *)view didFinishNavigation:(WKNavigation *)navigation {
    if (view == self.view && sameOrigin(view.URL, self.origin) && libraryPath(view.URL)) {
        [self.window makeKeyAndOrderFront:nil];
        [self.main orderOut:nil];
    }
}

- (WKWebView *)webView:(WKWebView *)view createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
    forNavigationAction:(WKNavigationAction *)action windowFeatures:(WKWindowFeatures *)features {
    NSURL *url = action.request.URL;
    if (sameOrigin(url, self.origin) && libraryPath(url)) {
        [self load:url];
    } else if (!sameOrigin(url, self.appOrigin) && !sameOrigin(url, self.origin) &&
               ([url.scheme isEqual:@"https"] || [url.scheme isEqual:@"http"])) {
        [[NSWorkspace sharedWorkspace] openURL:url];
    }
    return nil;
}
@end

bool gulInstallLibrary(void *window, const char *mainOrigin, const char *libraryOrigin) {
    NSWindow *main = (__bridge NSWindow *)window;
    NSURL *origin = [NSURL URLWithString:@(libraryOrigin)];
    if (![origin.scheme isEqual:@"http"] || ![origin.host isEqual:@"127.0.0.1"] ||
        origin.port.integerValue < 1 || origin.port.integerValue > 65535 ||
        origin.path.length || origin.query || origin.fragment || origin.user || origin.password) return false;
    WKWebView *appView = nil;
    for (NSView *subview in main.contentView.subviews) {
        if ([subview isKindOfClass:[WKWebView class]]) { appView = (WKWebView *)subview; break; }
    }
    if (!appView) return false;
    GulLibraryWindow *delegate = [GulLibraryWindow new];
    delegate.main = main;
    delegate.appView = appView;
    delegate.appOrigin = [NSURL URLWithString:@(mainOrigin)];
    delegate.origin = origin;
    [appView.configuration.userContentController addScriptMessageHandler:delegate name:@"gulLibraryOpen"];
    [delegate release];
    return true;
}
