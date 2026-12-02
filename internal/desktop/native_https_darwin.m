//go:build darwin && !ios && !server

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <Security/Security.h>
#import <CommonCrypto/CommonDigest.h>
#import <objc/runtime.h>
#import "native_https_darwin.h"
#include <stdio.h>

// The identity getter is public on macOS 27. Older WebKit responses lack it.
@protocol GulMainFrameNavigationResponse <NSObject>
@property (nonatomic, readonly) WKNavigation *mainFrameNavigation;
@end

@interface GulPinnedDelegate : NSObject <WKNavigationDelegate, WKUIDelegate> {
@public
    uint8_t pin[CC_SHA256_DIGEST_LENGTH];
}
@property (nonatomic, strong) id<WKNavigationDelegate> originalNavigation;
@property (nonatomic, strong) id<WKUIDelegate> originalUI;
@property (nonatomic, strong) NSURL *origin;
@property (nonatomic) BOOL pinnedForNavigation;
@property (nonatomic) BOOL verifiedLoadFinished;
@property (nonatomic) BOOL trace;
@property (nonatomic, strong) WKNavigation *initialNavigation;
@property (nonatomic) BOOL initialNavigationStarted;
@property (nonatomic, strong) WKNavigation *currentNavigation;
@property (nonatomic, strong) WKNavigation *approvedNavigation;
@property (nonatomic, strong) WKNavigation *committedNavigation;
@property (nonatomic, strong) NSURL *approvedResponseURL;
@property (nonatomic) int64_t validFrom;
@property (nonatomic) int64_t validUntil;
@end

@interface GulForwardProbe : NSObject <WKNavigationDelegate>
@property (nonatomic) BOOL called;
@property (nonatomic) BOOL committed;
@property (nonatomic) BOOL cancelResponse;
@end

@implementation GulForwardProbe
- (void)webView:(WKWebView *)webView didStartProvisionalNavigation:(WKNavigation *)navigation {
    self.called = YES;
}
- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
    self.committed = YES;
}
- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    self.called = YES;
}
- (void)webView:(WKWebView *)webView decidePolicyForNavigationResponse:(WKNavigationResponse *)response
    decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
    decisionHandler(self.cancelResponse ? WKNavigationResponsePolicyCancel : WKNavigationResponsePolicyAllow);
}
- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {}
- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {}
@end

@interface GulNavigationWebViewProbe : NSObject
@property (nonatomic, strong) NSURL *URL;
@property (nonatomic) SecTrustRef serverTrust;
@property (nonatomic) BOOL stopped;
- (void)stopLoading;
@end
@implementation GulNavigationWebViewProbe
- (void)stopLoading { self.stopped = YES; }
@end

@interface GulNavigationResponseProbe : NSObject
@property (nonatomic, strong) NSURLResponse *response;
@property (nonatomic, getter=isForMainFrame) BOOL forMainFrame;
@property (nonatomic, strong) WKNavigation *mainFrameNavigation;
@end
@implementation GulNavigationResponseProbe
@end

@implementation GulPinnedDelegate

- (void)traceStage:(const char *)stage {
    if (self.trace) fprintf(stderr, "native HTTPS: %s\n", stage);
}

- (void)traceFailure:(const char *)stage error:(NSError *)error {
    if (self.trace) {
        fprintf(stderr, "native HTTPS: %s (%s %ld)\n", stage, error.domain.UTF8String, (long)error.code);
    }
}

- (BOOL)allowsURL:(NSURL *)url {
    if (!url || ![url.scheme isEqualToString:@"https"] ||
        ![url.host isEqualToString:@"127.0.0.1"] || url.user || url.password ||
        !url.port || ![url.port isEqualToNumber:self.origin.port]) {
        return NO;
    }
    return YES;
}

- (BOOL)matchesTrust:(SecTrustRef)trust {
    if (!trust) return NO;
    NSTimeInterval now = [NSDate date].timeIntervalSince1970;
    if (now < self.validFrom || now > self.validUntil) return NO;
    CFArrayRef chain = SecTrustCopyCertificateChain(trust);
    if (!chain || CFArrayGetCount(chain) == 0) {
        if (chain) CFRelease(chain);
        return NO;
    }
    SecCertificateRef leaf = (SecCertificateRef)CFArrayGetValueAtIndex(chain, 0);
    CFDataRef der = SecCertificateCopyData(leaf);
    uint8_t digest[CC_SHA256_DIGEST_LENGTH];
    BOOL matches = der && CC_SHA256(CFDataGetBytePtr(der), (CC_LONG)CFDataGetLength(der), digest) &&
        memcmp(digest, pin, sizeof(digest)) == 0;
    if (der) CFRelease(der);
    CFRelease(chain);
    return matches;
}

- (BOOL)respondsToSelector:(SEL)selector {
    return [super respondsToSelector:selector] ||
        [self.originalNavigation respondsToSelector:selector] ||
        [self.originalUI respondsToSelector:selector];
}

- (id)forwardingTargetForSelector:(SEL)selector {
    if ([self.originalNavigation respondsToSelector:selector]) return self.originalNavigation;
    if ([self.originalUI respondsToSelector:selector]) return self.originalUI;
    return [super forwardingTargetForSelector:selector];
}

- (BOOL)isOtherInitialNavigation:(WKNavigation *)navigation {
    // Wails starts an inert load while constructing the window. Its queued
    // callbacks can outlive stopLoading and arrive during the HTTPS load.
    return self.initialNavigation && navigation != self.initialNavigation;
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)action
    decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
    NSURL *url = action.request.URL;
    if (![self allowsURL:url]) {
        [self traceStage:[url.absoluteString isEqualToString:@"about:blank"] ?
            "inert navigation action denied" : "navigation action outside pinned origin denied"];
        decisionHandler(WKNavigationActionPolicyCancel);
        return;
    }
    if (!action.targetFrame) {
        [self traceStage:"new-window navigation action denied"];
        decisionHandler(WKNavigationActionPolicyCancel);
        return;
    }
    if ([self.originalNavigation respondsToSelector:_cmd]) {
        [self.originalNavigation webView:webView decidePolicyForNavigationAction:action decisionHandler:decisionHandler];
    } else {
        decisionHandler(WKNavigationActionPolicyAllow);
    }
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationResponse:(WKNavigationResponse *)response
    decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
    BOOL originAllowed = [self allowsURL:response.response.URL];
    WKNavigation *navigation = self.currentNavigation;
    if (response.isForMainFrame && [response respondsToSelector:@selector(mainFrameNavigation)]) {
        WKNavigation *responseNavigation = [(id<GulMainFrameNavigationResponse>)response mainFrameNavigation];
        if (responseNavigation && responseNavigation != navigation) {
            [self traceStage:"response belongs to another navigation"];
            decisionHandler(WKNavigationResponsePolicyCancel);
            return;
        }
    }
    // Do not let a trailing response from the inert page consume the
    // initial HTTPS navigation's TLS challenge or invalidate its proof.
    if (self.initialNavigation && !originAllowed) {
        [self traceStage:"startup response outside pinned origin denied"];
        decisionHandler(WKNavigationResponsePolicyCancel);
        return;
    }
    SecTrustRef trust = webView.serverTrust;
    BOOL trustMatched = trust ? [self matchesTrust:trust] : self.pinnedForNavigation;
    self.pinnedForNavigation = NO;
    if (response.isForMainFrame) {
        self.approvedNavigation = nil;
        self.approvedResponseURL = nil;
    }
    if (!originAllowed || !trustMatched) {
        [self traceStage:originAllowed ? "response pin rejected" : "response origin rejected"];
        decisionHandler(WKNavigationResponsePolicyCancel);
        return;
    }
    void (^checkedDecision)(WKNavigationResponsePolicy) = ^(WKNavigationResponsePolicy policy) {
        if (response.isForMainFrame && navigation && navigation == self.currentNavigation &&
            policy == WKNavigationResponsePolicyAllow) {
            self.approvedNavigation = navigation;
            self.approvedResponseURL = response.response.URL;
        }
        [self traceStage:policy == WKNavigationResponsePolicyAllow ? "response allowed" : "response blocked by Wails"];
        decisionHandler(policy);
    };
    if ([self.originalNavigation respondsToSelector:_cmd]) {
        [self.originalNavigation webView:webView decidePolicyForNavigationResponse:response decisionHandler:checkedDecision];
    } else {
        checkedDecision(WKNavigationResponsePolicyAllow);
    }
}

- (void)webView:(WKWebView *)webView didStartProvisionalNavigation:(WKNavigation *)navigation {
    if ([self isOtherInitialNavigation:navigation]) {
        [self traceStage:"unrelated startup provisional navigation ignored"];
        return;
    }
    [self traceStage:"provisional navigation started"];
    self.verifiedLoadFinished = NO;
    BOOL firstStartForTrackedRequest = self.initialNavigation && !self.initialNavigationStarted;
    if (self.initialNavigation) self.initialNavigationStarted = YES;
    self.currentNavigation = navigation;
    // The native request supplies an identity even before provisional start.
    // Keep an early response only for the first start of that exact request.
    if (!firstStartForTrackedRequest) {
        self.approvedNavigation = nil;
        self.approvedResponseURL = nil;
    }
    self.committedNavigation = nil;
    if ([self.originalNavigation respondsToSelector:_cmd]) {
        [self.originalNavigation webView:webView didStartProvisionalNavigation:navigation];
    }
}

- (void)clearNavigation {
    self.initialNavigation = nil;
    self.initialNavigationStarted = NO;
    self.currentNavigation = nil;
    self.approvedNavigation = nil;
    self.committedNavigation = nil;
    self.approvedResponseURL = nil;
    self.pinnedForNavigation = NO;
}

- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
    if ([self isOtherInitialNavigation:navigation]) {
        [self traceStage:"unrelated startup commit ignored"];
        return;
    }
    NSTimeInterval now = [NSDate date].timeIntervalSince1970;
    NSURL *committedURL = webView.URL;
    BOOL responseApproved = navigation && navigation == self.currentNavigation &&
        navigation == self.approvedNavigation && [self allowsURL:committedURL] &&
        [committedURL isEqual:self.approvedResponseURL] && now >= self.validFrom && now <= self.validUntil;
    // WebKit may omit serverTrust at commit after a pin-validated response.
    // Only this exact navigation and response can supply the missing proof.
    if (!responseApproved || (webView.serverTrust && ![self matchesTrust:webView.serverTrust])) {
        [self traceStage:responseApproved ? "commit pin rejected" : "commit missing matching response proof"];
        if (navigation == self.currentNavigation) [self clearNavigation];
        [webView stopLoading];
        return;
    }
    [self traceStage:"verified navigation committed"];
    self.committedNavigation = navigation;
    self.approvedNavigation = nil;
    if ([self.originalNavigation respondsToSelector:_cmd]) {
        [self.originalNavigation webView:webView didCommitNavigation:navigation];
    }
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    if (!navigation || navigation != self.currentNavigation || navigation != self.committedNavigation) {
        [self traceStage:"finish ignored without verified navigation"];
        return;
    }
    self.verifiedLoadFinished = YES;
    [self traceStage:"verified navigation finished"];
    [self clearNavigation];
    if ([self.originalNavigation respondsToSelector:_cmd]) {
        [self.originalNavigation webView:webView didFinishNavigation:navigation];
    }
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    if ([self isOtherInitialNavigation:navigation]) return;
    [self traceFailure:"provisional navigation failed" error:error];
    if (navigation == self.currentNavigation) [self clearNavigation];
    if ([self.originalNavigation respondsToSelector:_cmd]) {
        [self.originalNavigation webView:webView didFailProvisionalNavigation:navigation withError:error];
    }
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    if ([self isOtherInitialNavigation:navigation]) return;
    [self traceFailure:"navigation failed" error:error];
    if (navigation == self.currentNavigation) [self clearNavigation];
    if ([self.originalNavigation respondsToSelector:_cmd]) {
        [self.originalNavigation webView:webView didFailNavigation:navigation withError:error];
    }
}

- (void)webView:(WKWebView *)webView didReceiveAuthenticationChallenge:(NSURLAuthenticationChallenge *)challenge
    completionHandler:(void (^)(NSURLSessionAuthChallengeDisposition, NSURLCredential *))completionHandler {
    NSURLProtectionSpace *space = challenge.protectionSpace;
    if (![space.authenticationMethod isEqualToString:NSURLAuthenticationMethodServerTrust] ||
        ![space.protocol isEqualToString:@"https"] ||
        ![space.host isEqualToString:@"127.0.0.1"] ||
        space.port != self.origin.port.integerValue || !space.serverTrust) {
        [self traceStage:"TLS challenge scope rejected"];
        completionHandler(NSURLSessionAuthChallengeCancelAuthenticationChallenge, nil);
        return;
    }
    BOOL challengeMatched = [self matchesTrust:space.serverTrust];
    if (!challengeMatched) {
        [self traceStage:"TLS challenge pin rejected"];
        completionHandler(NSURLSessionAuthChallengeCancelAuthenticationChallenge, nil);
        return;
    }
    [self traceStage:"TLS challenge pin accepted"];
    self.pinnedForNavigation = YES;
    completionHandler(NSURLSessionAuthChallengeUseCredential,
        [NSURLCredential credentialForTrust:space.serverTrust]);
}

- (WKWebView *)webView:(WKWebView *)webView createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
    forNavigationAction:(WKNavigationAction *)navigationAction windowFeatures:(WKWindowFeatures *)windowFeatures {
    return nil;
}
@end

static const char gulDelegateKey;

// NSApplication terminate exits the process without returning through Go.
// Stop the event loop instead so the caller reports errors and drains its core.
void gulStopNativeApplication(void) {
    [NSApp stop:nil];
    NSEvent *wake = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
        location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0
        context:nil subtype:0 data1:0 data2:0];
    [NSApp postEvent:wake atStart:YES];
}

static WKWebView *gulWindowWebView(void *windowPointer) {
    if (![NSThread isMainThread] || !windowPointer) return nil;
    NSWindow *window = (__bridge NSWindow *)windowPointer;
    for (NSView *view in window.contentView.subviews) {
        if ([view isKindOfClass:[WKWebView class]]) return (WKWebView *)view;
    }
    return nil;
}

bool gulBeginNativeHTTPS(void *windowPointer) {
    WKWebView *view = gulWindowWebView(windowPointer);
    GulPinnedDelegate *delegate = view ? objc_getAssociatedObject(view, &gulDelegateKey) : nil;
    if (!delegate || delegate.currentNavigation || delegate.verifiedLoadFinished) return false;
    NSURL *url = [NSURL URLWithString:@"/" relativeToURL:delegate.origin].absoluteURL;
    WKNavigation *navigation = [view loadRequest:[NSURLRequest requestWithURL:url]];
    if (!navigation) return false;
    delegate.initialNavigationStarted = delegate.currentNavigation == navigation;
    delegate.initialNavigation = navigation;
    delegate.currentNavigation = navigation;
    [delegate traceStage:"tracked pinned HTTPS request submitted"];
    return true;
}

bool gulNativeHTTPSReady(void *windowPointer) {
    WKWebView *view = gulWindowWebView(windowPointer);
    GulPinnedDelegate *delegate = view ? objc_getAssociatedObject(view, &gulDelegateKey) : nil;
    return delegate.verifiedLoadFinished;
}

bool gulInstallNativeHTTPS(void *windowPointer, const char *originString, const uint8_t *pin, const char *scriptString,
                           int64_t validFrom, int64_t validUntil, bool trace) {
    if (!originString || !pin || !scriptString) return false;
    WKWebView *webView = gulWindowWebView(windowPointer);
    if (!webView || objc_getAssociatedObject(webView, &gulDelegateKey)) return false;
    NSURL *origin = [NSURL URLWithString:[NSString stringWithUTF8String:originString]];
    NSString *script = [NSString stringWithUTF8String:scriptString];
    if (!origin || !script || ![origin.scheme isEqualToString:@"https"] ||
        ![origin.host isEqualToString:@"127.0.0.1"] || !origin.port) return false;
    [webView stopLoading];
    GulPinnedDelegate *delegate = [GulPinnedDelegate new];
    delegate.trace = trace;
    delegate.originalNavigation = webView.navigationDelegate;
    delegate.originalUI = webView.UIDelegate;
    delegate.origin = origin;
    delegate.validFrom = validFrom;
    delegate.validUntil = validUntil;
    memcpy(delegate->pin, pin, CC_SHA256_DIGEST_LENGTH);
    if (script.length > 0) {
        WKUserScript *bootstrap = [[WKUserScript alloc] initWithSource:script
            injectionTime:WKUserScriptInjectionTimeAtDocumentStart forMainFrameOnly:YES];
        [webView.configuration.userContentController addUserScript:bootstrap];
    }
    objc_setAssociatedObject(webView, &gulDelegateKey, delegate, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
    webView.navigationDelegate = delegate;
    webView.UIDelegate = delegate;
    [delegate traceStage:"pin and document-start bootstrap installed"];
    return true;
}

bool gulProbeNativeHTTPS(const char *originString, const char *candidateString, const uint8_t *pin,
                         const uint8_t *derBytes, int derLength, int64_t validFrom, int64_t validUntil) {
    if (!originString || !candidateString || !pin || !derBytes || derLength <= 0) return false;
    GulPinnedDelegate *delegate = [GulPinnedDelegate new];
    delegate.origin = [NSURL URLWithString:[NSString stringWithUTF8String:originString]];
    delegate.validFrom = validFrom;
    delegate.validUntil = validUntil;
    memcpy(delegate->pin, pin, CC_SHA256_DIGEST_LENGTH);
    if (![delegate allowsURL:[NSURL URLWithString:[NSString stringWithUTF8String:candidateString]]]) return false;
    CFDataRef data = CFDataCreate(kCFAllocatorDefault, derBytes, derLength);
    SecCertificateRef certificate = SecCertificateCreateWithData(kCFAllocatorDefault, data);
    CFRelease(data);
    if (!certificate) return false;
    SecTrustRef trust = nil;
    SecPolicyRef policy = SecPolicyCreateBasicX509();
    OSStatus status = SecTrustCreateWithCertificates(certificate, policy, &trust);
    CFRelease(policy);
    CFRelease(certificate);
    BOOL matches = status == errSecSuccess && [delegate matchesTrust:trust];
    if (trust) CFRelease(trust);
    return matches;
}

bool gulProbeDelegateForwarding(void) {
    GulForwardProbe *original = [GulForwardProbe new];
    GulPinnedDelegate *wrapper = [GulPinnedDelegate new];
    wrapper.originalNavigation = original;
    SEL selector = @selector(webView:didStartProvisionalNavigation:);
    if (![wrapper respondsToSelector:selector]) return false;
    WKWebView *webView = (WKWebView *)[NSObject new];
    [(id<WKNavigationDelegate>)wrapper webView:webView didStartProvisionalNavigation:nil];
    return original.called;
}

uint32_t gulProbeNativeNavigation(const char *originString, const uint8_t *pin,
                                 const uint8_t *derBytes, int derLength,
                                 const uint8_t *otherBytes, int otherLength,
                                 int64_t validFrom, int64_t validUntil, int scenario) {
    GulPinnedDelegate *delegate = [GulPinnedDelegate new];
    delegate.origin = [NSURL URLWithString:[NSString stringWithUTF8String:originString]];
    delegate.validFrom = validFrom;
    delegate.validUntil = validUntil;
    memcpy(delegate->pin, pin, CC_SHA256_DIGEST_LENGTH);
    GulForwardProbe *original = [GulForwardProbe new];
    delegate.originalNavigation = original;
    GulNavigationWebViewProbe *view = [GulNavigationWebViewProbe new];
    view.URL = [delegate.origin URLByAppendingPathComponent:@""];
    WKWebView *webView = (WKWebView *)view;
    WKNavigation *navigation = (WKNavigation *)[NSObject new];
    if (scenario == 13 || scenario == 14) {
        delegate.initialNavigation = navigation;
        delegate.currentNavigation = navigation;
    } else {
        [delegate webView:webView didStartProvisionalNavigation:navigation];
    }
    original.called = NO;

    CFDataRef data = CFDataCreate(kCFAllocatorDefault, derBytes, derLength);
    SecCertificateRef certificate = SecCertificateCreateWithData(kCFAllocatorDefault, data);
    CFRelease(data);
    SecTrustRef trust = nil;
    SecPolicyRef policy = SecPolicyCreateBasicX509();
    SecTrustCreateWithCertificates(certificate, policy, &trust);
    CFRelease(policy);
    CFRelease(certificate);
    __block uint32_t result = 0;
    if (scenario != 1 && scenario != 12) {
        // Supply the challenge's verified leaf before driving the response and commit callbacks.
        if ([delegate matchesTrust:trust]) {
            delegate.pinnedForNavigation = YES;
            result |= 1;
        }
    }
    GulNavigationResponseProbe *response = [GulNavigationResponseProbe new];
    NSURL *responseURL = scenario == 2 ? [NSURL URLWithString:@"https://localhost:43121/"] : view.URL;
    response.response = [[NSURLResponse alloc] initWithURL:responseURL MIMEType:@"text/html"
        expectedContentLength:0 textEncodingName:@"utf-8"];
    response.forMainFrame = scenario != 9;
    original.cancelResponse = scenario == 7;
    if (scenario == 12) view.serverTrust = trust;
    if (scenario == 13 || scenario == 14) {
        GulNavigationResponseProbe *inert = [GulNavigationResponseProbe new];
        inert.forMainFrame = YES;
        WKNavigation *otherNavigation = (WKNavigation *)[NSObject new];
        inert.mainFrameNavigation = otherNavigation;
        inert.response = [[NSURLResponse alloc] initWithURL:[NSURL URLWithString:@"about:blank"]
            MIMEType:@"text/html" expectedContentLength:0 textEncodingName:@"utf-8"];
        [delegate webView:webView didStartProvisionalNavigation:otherNavigation];
        [delegate webView:webView decidePolicyForNavigationResponse:(WKNavigationResponse *)inert
            decisionHandler:^(WKNavigationResponsePolicy value) { if (value != WKNavigationResponsePolicyCancel) result |= 32; }];
        [delegate webView:webView didCommitNavigation:otherNavigation];
        [delegate webView:webView didFinishNavigation:otherNavigation];
        if (original.called || original.committed) result |= 64;
        response.mainFrameNavigation = scenario == 13 ? navigation : otherNavigation;
    }
    [delegate webView:webView decidePolicyForNavigationResponse:(WKNavigationResponse *)response
        decisionHandler:^(WKNavigationResponsePolicy value) { if (value == WKNavigationResponsePolicyAllow) result |= 2; }];
    if (scenario == 13 || scenario == 14) {
        [delegate webView:webView didStartProvisionalNavigation:navigation];
        original.called = NO;
    }
    if (scenario == 3) {
        navigation = (WKNavigation *)[NSObject new];
        [delegate webView:webView didStartProvisionalNavigation:navigation];
        original.called = NO;
    } else if (scenario == 4) {
        [delegate webView:webView didFailNavigation:navigation withError:[NSError errorWithDomain:NSURLErrorDomain code:NSURLErrorCancelled userInfo:nil]];
    } else if (scenario == 5) {
        delegate.validUntil = (int64_t)[NSDate date].timeIntervalSince1970 - 1;
    } else if (scenario == 10) {
        [delegate webView:webView didFailProvisionalNavigation:navigation withError:[NSError errorWithDomain:NSURLErrorDomain code:NSURLErrorCancelled userInfo:nil]];
    } else if (scenario == 11) {
        view.URL = [delegate.origin URLByAppendingPathComponent:@"different"];
    }
    SecTrustRef otherTrust = nil;
    if (scenario == 6) {
        data = CFDataCreate(kCFAllocatorDefault, otherBytes, otherLength);
        certificate = SecCertificateCreateWithData(kCFAllocatorDefault, data);
        CFRelease(data);
        policy = SecPolicyCreateBasicX509();
        SecTrustCreateWithCertificates(certificate, policy, &otherTrust);
        CFRelease(policy);
        CFRelease(certificate);
        view.serverTrust = otherTrust;
    }
    [delegate webView:webView didCommitNavigation:navigation];
    if (view.stopped) result |= 4;
    if (original.committed) result |= 8;
    if (!view.stopped) [delegate webView:webView didFinishNavigation:navigation];
    if (original.called) result |= 16;
    if (scenario == 8) {
        navigation = (WKNavigation *)[NSObject new];
        [delegate webView:webView didStartProvisionalNavigation:navigation];
        original.called = NO;
        original.committed = NO;
        [delegate webView:webView didCommitNavigation:navigation];
        if (view.stopped) result |= 4;
    }
    if (otherTrust) CFRelease(otherTrust);
    if (trust) CFRelease(trust);
    return result;
}
