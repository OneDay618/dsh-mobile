#import <UIKit/UIKit.h>
#import <WebKit/WebKit.h>
#import <spawn.h>
#import <sys/stat.h>
#import <fcntl.h>
#import <errno.h>
#import <string.h>
#import <unistd.h>

extern int errno;

@interface AppDelegate : UIResponder <UIApplicationDelegate>
@property (nonatomic, strong) UIWindow *window;
@property (nonatomic, strong) WKWebView *web;
@property (nonatomic, copy) NSString *logPath;
@property (nonatomic, assign) int spawnRc;
@property (nonatomic, assign) int childPid;
@property (nonatomic, assign) int tries;
@property (nonatomic, assign) BOOL uiLoaded;
@end

@implementation AppDelegate

- (BOOL)application:(UIApplication *)application
    didFinishLaunchingWithOptions:(NSDictionary *)launchOptions {
    self.tries = 0;
    self.spawnRc = -999;
    self.childPid = 0;
    self.uiLoaded = NO;

    self.logPath = [NSTemporaryDirectory() stringByAppendingPathComponent:@"dsh.log"];
    [@"" writeToFile:self.logPath atomically:YES encoding:NSUTF8StringEncoding error:nil];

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
    [self startCore];
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.4 * NSEC_PER_SEC)),
                   dispatch_get_main_queue(), ^{ [self pollServer]; });
    return YES;
}

- (void)startCore {
    NSString *path = [[NSBundle mainBundle] pathForResource:@"dsh" ofType:nil];
    if (!path) {
        self.spawnRc = -1;
        [self appendLog:@"bundle 里找不到 dsh 可执行文件\n"];
        return;
    }
    chmod([path fileSystemRepresentation], 0755);
    [self appendLog:[NSString stringWithFormat:@"core path: %@\n", path]];

    posix_spawn_file_actions_t fa;
    posix_spawn_file_actions_init(&fa);
    // stdout / stderr 重定向到日志
    posix_spawn_file_actions_addopen(&fa, 1, [self.logPath fileSystemRepresentation],
                                     O_WRONLY | O_CREAT | O_APPEND, 0644);
    posix_spawn_file_actions_addopen(&fa, 2, [self.logPath fileSystemRepresentation],
                                     O_WRONLY | O_CREAT | O_APPEND, 0644);

    char *argv[] = {(char *)[path fileSystemRepresentation], NULL};
    char *envp[] = {
        "PATH=/var/jb/usr/bin:/var/jb/bin:/usr/bin:/bin:/usr/sbin:/sbin",
        "HOME=/var/mobile",
        "TMPDIR=/tmp",
        "DSH_PORT=8765",
        NULL
    };

    pid_t pid = 0;
    int rc = posix_spawn(&pid, [path fileSystemRepresentation], &fa, NULL, argv, envp);
    posix_spawn_file_actions_destroy(&fa);

    self.spawnRc = rc;
    self.childPid = (int)pid;
    NSString *msg = [NSString stringWithFormat:@"spawn rc=%d errno=%d(%s) pid=%d\n",
                     rc, errno, strerror(errno), (int)pid];
    [self appendLog:msg];
    NSLog(@"%@", msg);
}

- (void)appendLog:(NSString *)s {
    NSFileHandle *fh = [NSFileHandle fileHandleForWritingAtPath:self.logPath];
    if (!fh) { return; }
    [fh seekToEndOfFile];
    [fh writeData:[s dataUsingEncoding:NSUTF8StringEncoding]];
    [fh closeFile];
}

- (NSString *)readLog {
    NSString *s = [NSString stringWithContentsOfFile:self.logPath
                                            encoding:NSUTF8StringEncoding
                                               error:nil];
    if (!s) { return @""; }
    if (s.length > 4000) {
        s = [s substringFromIndex:s.length - 4000];
    }
    return s;
}

- (void)showDiagPage {
    NSString *html =
    @"<!doctype html><html><head><meta name=viewport content='width=device-width,initial-scale=1'>"
    "<style>body{background:#0b0d10;color:#e8eaed;font:13px -apple-system;margin:0;padding:14px}"
    "h3{margin:0 0 10px;font-size:15px}.k{color:#8b949e}"
    "pre{background:#151a21;border:1px solid #242c37;border-radius:10px;padding:10px;"
    "white-space:pre-wrap;word-break:break-all;font-size:11.5px;max-height:60vh;overflow:auto}"
    ".bad{color:#ff6b6b}.ok{color:#3fb950}</style></head><body>"
    "<h3>DSH 启动诊断</h3>"
    "<div class=k>spawn: <span id=rc>…</span></div>"
    "<div class=k>pid: <span id=pid>…</span></div>"
    "<div class=k>ping: <span id=ping>等待</span></div>"
    "<pre id=log>读取中…</pre>"
    "<script>function setState(rc,pid,pingOk,log){"
    "document.getElementById('rc').textContent=rc;"
    "document.getElementById('pid').textContent=pid;"
    "var p=document.getElementById('ping');p.textContent=pingOk?'通':'不通';"
    "p.className=pingOk?'ok':'bad';"
    "document.getElementById('log').textContent=log||'(空)';}</script>"
    "</body></html>";
    [self.web loadHTMLString:html baseURL:nil];
}

- (void)pollServer {
    if (self.tries > 200) {
        [self updateDiagWithPing:NO];
        return;
    }
    self.tries += 1;
    NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:
        [NSURL URLWithString:@"http://127.0.0.1:8765/ping"]];
    req.timeoutInterval = 1.5;
    req.cachePolicy = NSURLRequestReloadIgnoringLocalCacheData;

    __weak typeof(self) weakSelf = self;
    NSURLSessionDataTask *task = [[NSURLSession sharedSession] dataTaskWithRequest:req
        completionHandler:^(NSData *data, NSURLResponse *resp, NSError *err) {
            __strong typeof(weakSelf) self2 = weakSelf;
            if (!self2) { return; }
            NSString *body = data ? [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] : nil;
            BOOL ok = (body && [body containsString:@"ok"]);
            dispatch_async(dispatch_get_main_queue(), ^{
                if (ok && !self2.uiLoaded) {
                    self2.uiLoaded = YES;
                    [self2 loadUI];
                } else if (!ok) {
                    [self2 updateDiagWithPing:NO];
                    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.5 * NSEC_PER_SEC)),
                                   dispatch_get_main_queue(), ^{ [self2 pollServer]; });
                }
            });
        }];
    [task resume];
}

- (void)updateDiagWithPing:(BOOL)ok {
    if (self.uiLoaded) { return; }
    NSData *logData = [[self readLog] dataUsingEncoding:NSUTF8StringEncoding];
    NSString *logJson = @"\"\"";
    if (logData) {
        logJson = [[NSString alloc] initWithData:[NSJSONSerialization dataWithJSONObject:@[[[NSString alloc] initWithData:logData encoding:NSUTF8StringEncoding]] options:0 error:nil] encoding:NSUTF8StringEncoding];
        if (logJson.length >= 2) {
            logJson = [logJson substringWithRange:NSMakeRange(1, logJson.length - 2)];
        }
    }
    NSString *js = [NSString stringWithFormat:@"setState(%d,%d,%@,%@)",
                    self.spawnRc, self.childPid, ok ? @"true" : @"false", logJson];
    [self.web evaluateJavaScript:js completionHandler:nil];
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
