#import <Foundation/Foundation.h>
#import <UIKit/UIKit.h>
#import <dlfcn.h>
#import <mach/mach_time.h>
#import <unistd.h>
// IOSurface / SkyLight 手写声明（theos SDK 没带这个头）
typedef struct __IOSurface *IOSurfaceRef;
extern IOSurfaceRef IOSurfaceCreate(CFDictionaryRef properties);
extern int IOSurfaceLock(IOSurfaceRef buffer, uint32_t options, uint32_t *seed);
extern int IOSurfaceUnlock(IOSurfaceRef buffer, uint32_t options, uint32_t *seed);
extern void *IOSurfaceGetBaseAddress(IOSurfaceRef buffer);
extern size_t IOSurfaceGetBytesPerRow(IOSurfaceRef buffer);

typedef struct __IOHIDEvent *IOHIDEventRef;
typedef struct __IOHIDEventSystemClient *IOHIDEventSystemClientRef;

static IOHIDEventSystemClientRef gClient = NULL;
static IOHIDEventRef (*pFingerEvent)(CFAllocatorRef, uint64_t, uint32_t, uint32_t,
                                     uint32_t, double, double, double, double, double) = NULL;
static void (*pDispatch)(IOHIDEventSystemClientRef, IOHIDEventRef) = NULL;
static IOHIDEventSystemClientRef (*pCreateClient)(CFAllocatorRef) = NULL;
static void (*pSetInt)(IOHIDEventRef, uint32_t, long) = NULL;
static void (*pSetDispatchQueue)(IOHIDEventSystemClientRef, dispatch_queue_t) = NULL;
static IOHIDEventSystemClientRef (*pCreateWithType)(CFAllocatorRef, int, CFDictionaryRef) = NULL;
static char gClientMode[64] = "none";
static IOHIDEventRef (*pDigitizerEvent)(CFAllocatorRef, uint64_t, int, uint32_t, uint32_t,
                                        uint32_t, uint32_t, double, double, double,
                                        double, double, int, int, void *, uint32_t,
                                        uint32_t, uint32_t) = NULL;

#define kIsDisplayIntegrated 0x0003000E
#define kDigitizerIndex      0x0003000A
#define kTransducerHand      3
#define kMaskRange           0x01
#define kMaskTouch           0x02
static char gErr[256] = "not-init";

// UIKit 调用必须在主线程；Go goroutine 里调用 C 函数时线程不是主线程
static void runOnMain(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else {
        dispatch_sync(dispatch_get_main_queue(), block);
    }
}

static void ensureHID(void) {
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        void *h = dlopen("/System/Library/PrivateFrameworks/IOKit.framework/IOKit", RTLD_LAZY);
        if (!h) {
            snprintf(gErr, sizeof(gErr), "dlopen IOKit failed: %s", dlerror());
            return;
        }
        pCreateClient = dlsym(h, "IOHIDEventSystemClientCreate");
        pDispatch = dlsym(h, "IOHIDEventSystemClientDispatchEvent");
        pFingerEvent = dlsym(h, "IOHIDEventCreateDigitizerFingerEvent");
        pSetInt = dlsym(h, "IOHIDEventSetIntegerValue");
        pCreateWithType = dlsym(h, "IOHIDEventSystemClientCreateWithType");
        pSetDispatchQueue = dlsym(h, "IOHIDEventSystemClientSetDispatchQueue");
        pDigitizerEvent = dlsym(h, "IOHIDEventCreateDigitizerEvent");
        if (!pCreateClient || !pDispatch || !pFingerEvent) {
            snprintf(gErr, sizeof(gErr), "dlsym missing: client=%p dispatch=%p finger=%p",
                     pCreateClient, pDispatch, pFingerEvent);
            return;
        }
        // 关键：注入型 client（type=2），普通 Create 只是观察者，派发无效
        if (pCreateWithType) {
            gClient = pCreateWithType(kCFAllocatorDefault, 2, NULL);
            if (gClient) { snprintf(gClientMode, sizeof(gClientMode), "inject"); }
        }
        if (!gClient) {
            gClient = pCreateClient(kCFAllocatorDefault);
            if (gClient) { snprintf(gClientMode, sizeof(gClientMode), "monitor"); }
        }
        if (gClient && pSetDispatchQueue) {
            pSetDispatchQueue(gClient, dispatch_get_main_queue());
        }
        if (!gClient) {
            snprintf(gErr, sizeof(gErr), "IOHIDEventSystemClientCreate returned NULL");
            return;
        }
        snprintf(gErr, sizeof(gErr), "ok");
    });
}

const char *dsh_hid_status(void) {
    ensureHID();
    static char buf[160];
    snprintf(buf, sizeof(buf), "%s (client=%s)", gErr, gClientMode);
    return buf;
}

static void fireFinger(double x, double y, uint32_t mask) {
    if (!pFingerEvent) { return; }
    IOHIDEventRef ev = pFingerEvent(kCFAllocatorDefault, mach_absolute_time(),
                                    1, 1, mask, x, y, 0, 0, 0);
    if (!ev) { return; }
    if (pSetInt) {
        pSetInt(ev, kIsDisplayIntegrated, 1);
        pSetInt(ev, kDigitizerIndex, 0);
    }
    if (pDispatch) { pDispatch(gClient, ev); }
    CFRelease(ev);
}

static void fireDigitizer(double x, double y, uint32_t mask) {
    if (!pDigitizerEvent) { return; }
    IOHIDEventRef ev = pDigitizerEvent(kCFAllocatorDefault, mach_absolute_time(),
                                       kTransducerHand, 0, 1, mask, 0,
                                       x, y, 0, 0, 0, 0, 0, NULL, 0, 0, 0);
    if (!ev) { return; }
    if (pSetInt) {
        pSetInt(ev, kIsDisplayIntegrated, 1);
        pSetInt(ev, kDigitizerIndex, 0);
    }
    if (pDispatch) { pDispatch(gClient, ev); }
    CFRelease(ev);
}

static int tap_main(double px, double py) {
    if (!gClient) { return -1; }
    CGSize s = [UIScreen mainScreen].bounds.size;
    if (s.width <= 0 || s.height <= 0) { return -2; }
    double x = px / s.width;
    double y = py / s.height;

    // 1) finger 事件（带 IsDisplayIntegrated）
    fireFinger(x, y, kMaskRange | kMaskTouch);
    usleep(40000);
    fireFinger(x, y, kMaskRange);
    usleep(40000);
    // 2) digitizer hand 事件（带 IsDisplayIntegrated）
    fireDigitizer(x, y, kMaskRange | kMaskTouch);
    usleep(40000);
    fireDigitizer(x, y, kMaskRange);
    return 0;
}

int dsh_tap(double px, double py) {
    ensureHID();
    __block int rc = -99;
    runOnMain(^{ rc = tap_main(px, py); });
    return rc;
}

int dsh_swipe(double x1, double y1, double x2, double y2, int ms) {
    ensureHID();
    if (!gClient) { return -1; }
    CGSize s = [UIScreen mainScreen].bounds.size;
    double ax = x1 / s.width, ay = y1 / s.height;
    double bx = x2 / s.width, by = y2 / s.height;
    int steps = 12;
    if (ms <= 0) { ms = 300; }
    int stepDelay = ms / steps;
    if (stepDelay < 8) { stepDelay = 8; }

    IOHIDEventRef down = pFingerEvent(kCFAllocatorDefault, mach_absolute_time(), 1, 1, 0x3, ax, ay, 0, 0, 0);
    pDispatch(gClient, down);
    CFRelease(down);
    usleep(stepDelay * 1000);

    for (int i = 1; i <= steps; i++) {
        double t = (double)i / steps;
        double cx = ax + (bx - ax) * t;
        double cy = ay + (by - ay) * t;
        IOHIDEventRef mv = pFingerEvent(kCFAllocatorDefault, mach_absolute_time(), 1, 1, 0x2, cx, cy, 0, 0, 0);
        pDispatch(gClient, mv);
        CFRelease(mv);
        usleep(stepDelay * 1000);
    }

    IOHIDEventRef up = pFingerEvent(kCFAllocatorDefault, mach_absolute_time(), 1, 1, 0x0, bx, by, 0, 0, 0);
    pDispatch(gClient, up);
    CFRelease(up);
    return 0;
}

int dsh_open(const char *bundleID) {
    NSString *bid = [NSString stringWithUTF8String:bundleID];
    Class ws = NSClassFromString(@"LSApplicationWorkspace");
    if (!ws) {
        dlopen("/System/Library/PrivateFrameworks/MobileCoreServices.framework/MobileCoreServices", RTLD_LAZY);
        ws = NSClassFromString(@"LSApplicationWorkspace");
    }
    if (!ws) { return -1; }
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Warc-performSelector-leaks"
    id workspace = [ws performSelector:NSSelectorFromString(@"defaultWorkspace")];
    if (!workspace) { return -2; }
    BOOL ok = [workspace performSelector:NSSelectorFromString(@"openApplicationWithBundleID:")
                              withObject:bid];
#pragma clang diagnostic pop
    return ok ? 0 : -3;
}


static int (*pRenderDisplay)(uint32_t, CFStringRef, IOSurfaceRef, int, int) = NULL;
static mach_port_t (*pGetServerPort)(CFAllocatorRef) = NULL;
static char gShotLog[512] = "init";

static void ensureShot(void) {
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        const char *libs[] = {
            "/System/Library/PrivateFrameworks/SkyLight.framework/SkyLight",
            "/System/Library/Frameworks/IOSurface.framework/IOSurface",
            "/System/Library/PrivateFrameworks/QuartzCore.framework/QuartzCore",
            "/System/Library/PrivateFrameworks/BackBoardServices.framework/BackBoardServices",
            NULL
        };
        for (int i = 0; libs[i]; i++) {
            void *h = dlopen(libs[i], RTLD_LAZY);
            if (!h) { continue; }
            void *s = dlsym(h, "CARenderServerRenderDisplay");
            if (s) {
                pRenderDisplay = (int (*)(uint32_t, CFStringRef, IOSurfaceRef, int, int))s;
                void *p = dlsym(h, "CARenderServerGetServerPort");
                if (p) { pGetServerPort = (mach_port_t (*)(CFAllocatorRef))p; }
                break;
            }
        }
    });
}

const char *dsh_shot_status(void) {
    ensureShot();
    if (!pRenderDisplay) { return "no-render-symbol"; }
    return gShotLog;
}

static IOSurfaceRef makeSurface(int w, int h) {
    NSDictionary *props = @{
        (id)kIOSurfaceWidth: @(w),
        (id)kIOSurfaceHeight: @(h),
        (id)kIOSurfaceBytesPerElement: @4,
        (id)kIOSurfaceBytesPerRow: @(w * 4),
        (id)kIOSurfacePixelFormat: @0x42475241,
    };
    return IOSurfaceCreate((__bridge CFDictionaryRef)props);
}

static BOOL saveSurface(IOSurfaceRef surf, int w, int h, NSString *path) {
    IOSurfaceLock(surf, 0, NULL);
    void *base = IOSurfaceGetBaseAddress(surf);
    size_t stride = IOSurfaceGetBytesPerRow(surf);
    CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
    CGContextRef ctx = CGBitmapContextCreate(base, w, h, 8, stride, cs,
        kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Little);
    CGImageRef img = ctx ? CGBitmapContextCreateImage(ctx) : NULL;
    UIImage *ui = img ? [UIImage imageWithCGImage:img] : nil;
    NSData *png = ui ? UIImagePNGRepresentation(ui) : nil;
    IOSurfaceUnlock(surf, 0, NULL);
    if (ctx) CGContextRelease(ctx);
    if (img) CGImageRelease(img);
    CGColorSpaceRelease(cs);
    if (!png) { return NO; }
    return [png writeToFile:path atomically:YES];
}

static int shot_main(NSString *path) {
    if (!pRenderDisplay) { return -1; }

    CGSize sz = [UIScreen mainScreen].bounds.size;
    CGFloat scale = [UIScreen mainScreen].scale;
    int w = (int)(sz.width * scale);
    int h = (int)(sz.height * scale);
    if (w <= 0 || h <= 0) { return -2; }

    mach_port_t port = 0;
    if (pGetServerPort) { port = pGetServerPort(kCFAllocatorDefault); }

    struct { unsigned int display; CFStringRef name; const char *label; } combos[6];
    combos[0].display = port; combos[0].name = CFSTR("LCD");       combos[0].label = "port/LCD";
    combos[1].display = 0;    combos[1].name = CFSTR("LCD");       combos[1].label = "0/LCD";
    combos[2].display = 0;    combos[2].name = CFSTR("IOSurface"); combos[2].label = "0/IOSurface";
    combos[3].display = 1;    combos[3].name = CFSTR("LCD");       combos[3].label = "1/LCD";
    combos[4].display = port; combos[4].name = CFSTR("IOSurface"); combos[4].label = "port/IOSurface";
    combos[5].display = 0;    combos[5].name = NULL;               combos[5].label = "0/NULL";

    char log[512] = "";
    int lastRc = -99;
    for (int i = 0; i < 6; i++) {
        IOSurfaceRef surf = makeSurface(w, h);
        if (!surf) {
            snprintf(log + strlen(log), sizeof(log) - strlen(log), "[%s] surf=fail ", combos[i].label);
            continue;
        }
        int rc = pRenderDisplay(combos[i].display, combos[i].name, surf, 0, 0);
        snprintf(log + strlen(log), sizeof(log) - strlen(log), "[%s]=%d ", combos[i].label, rc);
        if (rc == 0) {
            if (saveSurface(surf, w, h, path)) {
                CFRelease(surf);
                snprintf(log + strlen(log), sizeof(log) - strlen(log), "OK");
                strncpy(gShotLog, log, sizeof(gShotLog) - 1);
                return 0;
            }
            snprintf(log + strlen(log), sizeof(log) - strlen(log), "save=fail ");
        }
        CFRelease(surf);
        lastRc = rc;
    }
    strncpy(gShotLog, log, sizeof(gShotLog) - 1);
    return (lastRc == 0) ? -6 : -4;
}

int dsh_shot(const char *path) {
    ensureShot();
    NSString *p = [NSString stringWithUTF8String:path];
    __block int rc = -99;
    runOnMain(^{ rc = shot_main(p); });
    return rc;
}


// ---------------- 延时执行：切到别的 App 之后仍然能注入 ----------------
static int execCommandLine(NSString *line);

int dsh_after(double seconds, const char *cmd) {
    NSString *c = [NSString stringWithUTF8String:cmd];
    if (seconds < 0) { seconds = 0; }

    __block UIBackgroundTaskIdentifier bg = UIBackgroundTaskInvalid;
    bg = [[UIApplication sharedApplication] beginBackgroundTaskWithExpirationHandler:^{
        if (bg != UIBackgroundTaskInvalid) {
            [[UIApplication sharedApplication] endBackgroundTask:bg];
            bg = UIBackgroundTaskInvalid;
        }
    }];

    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(seconds * NSEC_PER_SEC)),
                   dispatch_get_main_queue(), ^{
        execCommandLine(c);
        if (bg != UIBackgroundTaskInvalid) {
            [[UIApplication sharedApplication] endBackgroundTask:bg];
            bg = UIBackgroundTaskInvalid;
        }
    });
    return 0;
}

static int execCommandLine(NSString *line) {
    NSString *t = [line stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    NSArray *p = [t componentsSeparatedByString:@" "];
    if (p.count == 0) { return -1; }

    if ([p[0] isEqualToString:@"tap"] && p.count >= 3) {
        return dsh_tap([p[1] doubleValue], [p[2] doubleValue]);
    }
    if ([p[0] isEqualToString:@"swipe"] && p.count >= 5) {
        int ms = (p.count >= 6) ? [p[5] intValue] : 300;
        return dsh_swipe([p[1] doubleValue], [p[2] doubleValue],
                         [p[3] doubleValue], [p[4] doubleValue], ms);
    }
    if ([p[0] isEqualToString:@"open"] && p.count >= 2) {
        return dsh_open([p[1] UTF8String]);
    }
    return -2;
}


// 打开任意 URL（含私有 scheme），后台线程安全
int dsh_open_url(const char *u) {
    if (!u) { return -1; }
    NSString *s = [NSString stringWithUTF8String:u];
    NSURL *url = [NSURL URLWithString:s];
    if (!url) { return -2; }

    __block BOOL ok = NO;
    __block BOOL done = NO;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);

    dispatch_async(dispatch_get_main_queue(), ^{
        [[UIApplication sharedApplication] openURL:url options:@{} completionHandler:^(BOOL success) {
            ok = success; done = YES;
            dispatch_semaphore_signal(sem);
        }];
    });
    dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(4 * NSEC_PER_SEC)));
    if (!done) { return -3; }
    return ok ? 0 : -4;
}


// ================= 系统能力桥 =================
#import <AudioToolbox/AudioToolbox.h>
#import <AVFoundation/AVFoundation.h>
#import <UserNotifications/UserNotifications.h>

// 剪贴板
int dsh_clip_set(const char *s) {
    if (!s) return -1;
    NSString *v = [NSString stringWithUTF8String:s];
    __block int rc = -1;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    dispatch_async(dispatch_get_main_queue(), ^{
        [UIPasteboard generalPasteboard].string = v;
        rc = 0;
        dispatch_semaphore_signal(sem);
    });
    dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(3 * NSEC_PER_SEC)));
    return rc;
}

char gClipBuf[8192];
const char *dsh_clip_get(void) {
    __block NSString *v = nil;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    dispatch_async(dispatch_get_main_queue(), ^{
        v = [UIPasteboard generalPasteboard].string;
        dispatch_semaphore_signal(sem);
    });
    dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(3 * NSEC_PER_SEC)));
    if (!v) { gClipBuf[0] = 0; return gClipBuf; }
    const char *u = [v UTF8String];
    strncpy(gClipBuf, u ? u : "", sizeof(gClipBuf) - 1);
    gClipBuf[sizeof(gClipBuf) - 1] = 0;
    return gClipBuf;
}

// 本地通知
int dsh_notify(const char *title, const char *body) {
    NSString *t = [NSString stringWithUTF8String:title ? title : "DSH"];
    NSString *b = [NSString stringWithUTF8String:body ? body : ""];
    UNMutableNotificationContent *c = [[UNMutableNotificationContent alloc] init];
    c.title = t;
    c.body = b;
    c.sound = [UNNotificationSound defaultSound];
    UNTimeIntervalNotificationTrigger *tr = [UNTimeIntervalNotificationTrigger triggerWithTimeInterval:1 repeats:NO];
    UNNotificationRequest *req = [UNNotificationRequest requestWithIdentifier:[[NSUUID UUID] UUIDString]
                                                                    content:c trigger:tr];
    __block int rc = 0;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    [[UNUserNotificationCenter currentNotificationCenter] requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
        completionHandler:^(BOOL granted, NSError *err) {
            if (!granted) { rc = -2; dispatch_semaphore_signal(sem); return; }
            [[UNUserNotificationCenter currentNotificationCenter] addNotificationRequest:req withCompletionHandler:^(NSError *e) {
                rc = e ? -3 : 0;
                dispatch_semaphore_signal(sem);
            }];
        }];
    dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(5 * NSEC_PER_SEC)));
    return rc;
}

// 震动
int dsh_vibrate(void) {
    __block int rc = 0;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    dispatch_async(dispatch_get_main_queue(), ^{
        AudioServicesPlaySystemSound(kSystemSoundID_Vibrate);
        dispatch_semaphore_signal(sem);
    });
    dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(2 * NSEC_PER_SEC)));
    return rc;
}

// 朗读
static AVSpeechSynthesizer *gSynth = nil;
int dsh_say(const char *text) {
    if (!text) return -1;
    NSString *s = [NSString stringWithUTF8String:text];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!gSynth) { gSynth = [[AVSpeechSynthesizer alloc] init]; }
        AVSpeechUtterance *u = [AVSpeechUtterance speechUtteranceWithString:s];
        u.voice = [AVSpeechSynthesisVoice voiceWithLanguage:@"zh-CN"];
        u.rate = 0.5;
        [gSynth speakUtterance:u];
    });
    return 0;
}

// 列出已安装 App（bundleId \t 名称）
char gAppsBuf[65536];
const char *dsh_list_apps(void) {
    gAppsBuf[0] = 0;
    Class ws = NSClassFromString(@"LSApplicationWorkspace");
    if (!ws) {
        dlopen("/System/Library/PrivateFrameworks/MobileCoreServices.framework/MobileCoreServices", RTLD_LAZY);
        ws = NSClassFromString(@"LSApplicationWorkspace");
    }
    if (!ws) { return gAppsBuf; }
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Warc-performSelector-leaks"
    id workspace = [ws performSelector:NSSelectorFromString(@"defaultWorkspace")];
    NSArray *apps = [workspace performSelector:NSSelectorFromString(@"allInstalledApplications")];
#pragma clang diagnostic pop
    NSMutableString *out = [NSMutableString string];
    for (id app in apps) {
        @try {
            NSString *bid = [app performSelector:NSSelectorFromString(@"applicationIdentifier")];
            NSString *name = [app performSelector:NSSelectorFromString(@"localizedName")];
            if (bid.length) {
                [out appendFormat:@"%@\t%@\n", bid, name ?: @""];
            }
        } @catch (NSException *e) {}
        if (out.length > 60000) break;
    }
    const char *u = [out UTF8String];
    strncpy(gAppsBuf, u ? u : "", sizeof(gAppsBuf) - 1);
    return gAppsBuf;
}

// 设备信息
char gDevBuf[1024];
const char *dsh_device_info(void) {
    UIDevice *d = [UIDevice currentDevice];
    NSString *s = [NSString stringWithFormat:@"%@|%@|%@|%@|%.0fx%.0f@%.0fx",
                   d.model, d.systemName, d.systemVersion, d.name,
                   [UIScreen mainScreen].bounds.size.width,
                   [UIScreen mainScreen].bounds.size.height,
                   [UIScreen mainScreen].scale];
    const char *u = [s UTF8String];
    strncpy(gDevBuf, u ? u : "", sizeof(gDevBuf) - 1);
    return gDevBuf;
}
