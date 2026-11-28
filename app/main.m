#import <UIKit/UIKit.h>
#import <WebKit/WebKit.h>
#import <spawn.h>
#import <sys/stat.h>
#import <unistd.h>

extern char **environ;

@interface AppDelegate : UIResponder <UIApplicationDelegate>
@property (nonatomic, strong) UIWindow *window;
@property (nonatomic, strong) WKWebView *web;
@property (nonatomic, assign) int tries;
@end

@implementation AppDelegate

- (BOOL)application:(UIApplication *)application
    didFinishLaunchingWithOptions:(NSDictionary *)launchOptions {
    self.tries = 0;
    self.window = [[UIWindow alloc] initWithFrame:[UIScreen mainScreen].bounds];
    UIViewController *vc = [[UIViewController alloc] init];
    vc.view.backgroundColor = [UIColor blackColor];
    self.window.rootViewController = vc;
    [self.window makeKeyAndVisible];

    [self startCore];

    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    cfg.allowsInlineMediaPlayback = YES;
    self.web = [[WKWebView alloc] initWithFrame:[UIScreen mainScreen].bounds configuration:cfg];
    self.web.autoresizingMask = UIViewAutoresizingFlexibleWidth | UIViewAutoresizingFlexibleHeight;
    self.web.backgroundColor = [UIColor blackColor];
    self.web.opaque = NO;
    [vc.view addSubview:self.web];

    [self pollServer];
    return YES;
}

- (void)startCore {
    NSString *path = [[NSBundle mainBundle] pathForResource:@"dsh" ofType:nil];
    if (!path) {
        return;
    }
    chmod([path fileSystemRepresentation], 0755);

    pid_t pid = 0;
    posix_spawn_file_actions_t fa;
    posix_spawn_file_actions_init(&fa);
    char *argv[] = {(char *)[path fileSystemRepresentation], NULL};
    char *envp[] = {
        "PATH=/var/jb/usr/bin:/var/jb/bin:/usr/bin:/bin:/usr/sbin:/sbin",
        "HOME=/var/mobile",
        "DSH_PORT=8765",
        NULL
    };
    int rc = posix_spawn(&pid, [path fileSystemRepresentation], &fa, NULL, argv, envp);
    posix_spawn_file_actions_destroy(&fa);
    NSLog(@"dsh core spawn rc=%d pid=%d path=%@", rc, pid, path);
}

- (void)pollServer {
    if (self.tries > 160) {
        return;
    }
    self.tries += 1;
    NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:
        [NSURL URLWithString:@"http://127.0.0.1:8765/ping"]];
    req.timeoutInterval = 2.0;
    req.cachePolicy = NSURLRequestReloadIgnoringLocalCacheData;

    __weak typeof(self) weakSelf = self;
    NSURLSessionDataTask *task = [[NSURLSession sharedSession] dataTaskWithRequest:req
        completionHandler:^(NSData *data, NSURLResponse *resp, NSError *err) {
            __strong typeof(weakSelf) self2 = weakSelf;
            if (!self2) { return; }
            NSString *body = data ? [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] : nil;
            if (body && [body containsString:@"ok"]) {
                dispatch_async(dispatch_get_main_queue(), ^{ [self2 loadUI]; });
            } else {
                dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.25 * NSEC_PER_SEC)),
                               dispatch_get_main_queue(), ^{ [self2 pollServer]; });
            }
        }];
    [task resume];
}

- (void)loadUI {
    if (!self.web) { return; }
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
