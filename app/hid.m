#import <Foundation/Foundation.h>
#import <UIKit/UIKit.h>
#import <dlfcn.h>
#import <mach/mach_time.h>
#import <unistd.h>

typedef struct __IOHIDEvent *IOHIDEventRef;
typedef struct __IOHIDEventSystemClient *IOHIDEventSystemClientRef;

static IOHIDEventSystemClientRef gClient = NULL;
static IOHIDEventRef (*pFingerEvent)(CFAllocatorRef, uint64_t, uint32_t, uint32_t,
                                     uint32_t, double, double, double, double, double) = NULL;
static void (*pDispatch)(IOHIDEventSystemClientRef, IOHIDEventRef) = NULL;
static IOHIDEventSystemClientRef (*pCreateClient)(CFAllocatorRef) = NULL;
static char gErr[256] = "not-init";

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

int dsh_tap(double px, double py) {
    ensureHID();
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
