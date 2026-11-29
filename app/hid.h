#ifndef DSH_HID_H
#define DSH_HID_H

const char *dsh_hid_status(void);
int dsh_tap(double px, double py);
int dsh_swipe(double x1, double y1, double x2, double y2, int ms);
int dsh_open(const char *bundleID);

const char *dsh_shot_status(void);
int dsh_shot(const char *path);

int dsh_after(double seconds, const char *cmd);

int dsh_open_url(const char *url);

int dsh_clip_set(const char *s);
const char *dsh_clip_get(void);
int dsh_notify(const char *title, const char *body);
int dsh_vibrate(void);
int dsh_say(const char *text);
const char *dsh_list_apps(void);
const char *dsh_device_info(void);

#endif
