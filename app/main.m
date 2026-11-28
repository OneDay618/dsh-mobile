#import <UIKit/UIKit.h>
#import <WebKit/WebKit.h>

#include "libdsh.h"
#include "hid.h"

@interface AppDelegate : UIResponder <UIApplicationDelegate>
@property (nonatomic, strong) UIWindow *window;
@property (nonatomic, strong) WKWebView *web;
@property (nonatomic, assign) int tries;
@property (nonatomic, assign) BOOL uiLoaded;
@property (nonatomic, assign) int startRc;
@property (nonatomic, assign) BOOL external;
@end

@implementation AppDelegate

- (BOOL)application:(UIApplication *)application
    didFinishLaunchingWithOptions:(NSDictionary *)launchOptions {
    self.tries = 0;
    self.uiLoaded = NO;
    self.external = NO;

    self.window = [[UIWindow alloc] initWithFrame:[UIScreen mainScreen].bounds];
    UIViewController *vc = [[UIViewController alloc] init];
    vc.view.backgroundColor = [UIColor blackColor];
    self.window.rootViewController = vc;
    [self.window makeKeyAndVisible];

    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    cfg.allowsInlineMediaPlayback = YES;
    self.web = [[WKWebView alloc] initWithFrame:[UIScreen mainScreen].bounds configuration:cfg];
    self.web.autoresizingMask = UIViewAutoresizingFlexibleWidth | UIViewAutoresizingFlexibleHeight;
    self.web.backgroundColor = [UIColor blackColor];
    self.web.opaque = NO;
    [vc.view addSubview:self.web];

    [self showDiagPage];
    NSLog(@"HID status: %s", dsh_hid_status());
    [self probeExternalWithRetry:0];
    return YES;
}

- (void)showDiagPage {
    NSString *html =
    @"<!doctype html><html><head><meta name=viewport content='width=device-width,initial-scale=1'>"
    "<style>body{background:#0b0d10;color:#e8eaed;font:13px -apple-system;margin:0;padding:14px}"
    "h3{margin:0 0 10px;font-size:15px}.k{color:#8b949e}.bad{color:#ff6b6b}.ok{color:#3fb950}"
    "</style></head><body><h3>DSH 启动</h3>"
    "<div class=k>后端: <span id=rc>探测中…</span></div>"
    "<div class=k>ping: <span id=ping>等待</span></div>"
    "<script>function setState(rc,ok){document.getElementById('rc').textContent=rc;"
    "var p=document.getElementById('ping');p.textContent=ok?'通':'不通';"
    "p.className=ok?'ok':'bad';}</script></body></html>";
    [self.web loadHTMLString:html baseURL:nil];
}

// 先看有没有 root 守护进程（deb 装的 dshd），有就直接用，没有就在本进程内起 Go 内核
- (void)probeExternalWithRetry:(int)n {
    if (n > 6) {
        [self startInline];
        return;
    }
    NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:
        [NSURL URLWithString:@"http://127.0.0.1:8765/ping"]];
    req.timeoutInterval = 1.0;
    req.cachePolicy = NSURLRequestReloadIgnoringLocalCacheData;

    __weak typeof(self) weakSelf = self;
    NSURLSessionDataTask *task = [[NSURLSession sharedSession] dataTaskWithRequest:req
        completionHandler:^(NSData *data, NSURLResponse *resp, NSError *err) {
            __strong typeof(weakSelf) s = weakSelf;
            if (!s) { return; }
            NSString *body = data ? [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] : nil;
            if (body && [body containsString:@"ok"]) {
                s.external = YES;
                dispatch_async(dispatch_get_main_queue(), ^{
                    [s updateDiag:@"外部守护进程 (root)" ok:YES];
                    s.uiLoaded = YES;
                    [s loadUI];
                });
            } else {
                dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.4 * NSEC_PER_SEC)),
                               dispatch_get_main_queue(), ^{ [s probeExternalWithRetry:n + 1]; });
            }
        }];
    [task resume];
}

- (void)startInline {
    [self updateDiag:@"本进程内嵌内核（沙盒）" ok:NO];
    dispatch_async(dispatch_get_global_queue(DISPATCH_QUEUE_PRIORITY_DEFAULT, 0), ^{
        int rc = StartDSH(8765);
        dispatch_async(dispatch_get_main_queue(), ^{ self.startRc = rc; });
    });
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.0 * NSEC_PER_SEC)),
                   dispatch_get_main_queue(), ^{ [self pollServer]; });
}

- (void)updateDiag:(NSString *)text ok:(BOOL)ok {
    NSString *esc = [text stringByReplacingOccurrencesOfString:@"'" withString:@"\\'"];
    NSString *js = [NSString stringWithFormat:@"setState('%@',%@)", esc, ok ? @"true" : @"false"];
    [self.web evaluateJavaScript:js completionHandler:nil];
}

- (void)pollServer {
    if (self.tries > 120 || self.uiLoaded) { return; }
    self.tries += 1;
    NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:
        [NSURL URLWithString:@"http://127.0.0.1:8765/ping"]];
    req.timeoutInterval = 1.5;
    req.cachePolicy = NSURLRequestReloadIgnoringLocalCacheData;

    __weak typeof(self) weakSelf = self;
    NSURLSessionDataTask *task = [[NSURLSession sharedSession] dataTaskWithRequest:req
        completionHandler:^(NSData *data, NSURLResponse *resp, NSError *err) {
            __strong typeof(weakSelf) s = weakSelf;
            if (!s) { return; }
            NSString *body = data ? [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] : nil;
            BOOL ok = (body && [body containsString:@"ok"]);
            dispatch_async(dispatch_get_main_queue(), ^{
                if (ok) {
                    s.uiLoaded = YES;
                    [s loadUI];
                } else {
                    NSString *m = [NSString stringWithFormat:@"内嵌 rc=%d, 第 %d 次", s.startRc, s.tries];
                    [s updateDiag:m ok:NO];
                    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.5 * NSEC_PER_SEC)),
                                   dispatch_get_main_queue(), ^{ [s pollServer]; });
                }
            });
        }];
    [task resume];
}

- (void)loadUI {
    NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:
        [NSURL URLWithString:@"http://127.0.0.1:8765/"]];
    req.cachePolicy = NSURLRequestReloadIgnoringLocalCacheData;
    req.timeoutInterval = 15.0;
    [self.web loadRequest:req];
}

@end

int main(int argc, char *argv[]) {
    @autoreleasepool {
        return UIApplicationMain(argc, argv, nil, NSStringFromClass([AppDelegate class]));
    }
}
