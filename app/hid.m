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
        if (!pCreateClient || !pDispatch || !pFingerEvent) {
            snprintf(gErr, sizeof(gErr), "dlsym missing: client=%p dispatch=%p finger=%p",
                     pCreateClient, pDispatch, pFingerEvent);
            return;
        }
        gClient = pCreateClient(kCFAllocatorDefault);
        if (!gClient) {
            snprintf(gErr, sizeof(gErr), "IOHIDEventSystemClientCreate returned NULL");
            return;
        }
        snprintf(gErr, sizeof(gErr), "ok");
    });
}

const char *dsh_hid_status(void) {
    ensureHID();
    return gErr;
}

static int tap_main(double px, double py) {
    if (!gClient || !pFingerEvent || !pDispatch) {
        return -1;
    }
    CGSize s = [UIScreen mainScreen].bounds.size;
    if (s.width <= 0 || s.height <= 0) { return -2; }
    double x = px / s.width;
    double y = py / s.height;

    uint64_t t = mach_absolute_time();
    IOHIDEventRef down = pFingerEvent(kCFAllocatorDefault, t, 1, 1, 0x3, x, y, 0, 0, 0);
    if (!down) { return -3; }
    pDispatch(gClient, down);
    CFRelease(down);

    usleep(60000);

    IOHIDEventRef up = pFingerEvent(kCFAllocatorDefault, mach_absolute_time(), 1, 1, 0x0, x, y, 0, 0, 0);
    if (up) {
        pDispatch(gClient, up);
        CFRelease(up);
    }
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
            if (s) { pRenderDisplay = (int (*)(uint32_t, CFStringRef, IOSurfaceRef, int, int))s; break; }
        }
    });
}

const char *dsh_shot_status(void) {
    ensureShot();
    return pRenderDisplay ? "ok" : "no-render-symbol";
}

static int shot_main(NSString *path) {
    if (!pRenderDisplay) { return -1; }

    CGSize sz = [UIScreen mainScreen].bounds.size;
    CGFloat scale = [UIScreen mainScreen].scale;
    int w = (int)(sz.width * scale);
    int h = (int)(sz.height * scale);
    if (w <= 0 || h <= 0) { return -2; }

    NSDictionary *props = @{
        (id)kIOSurfaceWidth: @(w),
        (id)kIOSurfaceHeight: @(h),
        (id)kIOSurfaceBytesPerElement: @4,
        (id)kIOSurfaceBytesPerRow: @(w * 4),
        (id)kIOSurfacePixelFormat: @0x42475241,
    };
    IOSurfaceRef surf = IOSurfaceCreate((__bridge CFDictionaryRef)props);
    if (!surf) { return -3; }

    int rc = pRenderDisplay(0, CFSTR("LCD"), surf, 0, 0);
    if (rc != 0) { CFRelease(surf); return -4; }

    IOSurfaceLock(surf, 0, NULL);
    void *base = IOSurfaceGetBaseAddress(surf);
    size_t stride = IOSurfaceGetBytesPerRow(surf);
    CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
    CGContextRef ctx = CGBitmapContextCreate(base, w, h, 8, stride, cs,
        kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Little);
    CGImageRef img = CGBitmapContextCreateImage(ctx);
    UIImage *ui = [UIImage imageWithCGImage:img];
    NSData *png = UIImagePNGRepresentation(ui);
    IOSurfaceUnlock(surf, 0, NULL);

    if (ctx) CGContextRelease(ctx);
    if (img) CGImageRelease(img);
    CGColorSpaceRelease(cs);
    CFRelease(surf);
    if (!png) { return -5; }

    return [png writeToFile:path atomically:YES] ? 0 : -6;
}

int dsh_shot(const char *path) {
    ensureShot();
    NSString *p = [NSString stringWithUTF8String:path];
    __block int rc = -99;
    runOnMain(^{ rc = shot_main(p); });
    return rc;
}
