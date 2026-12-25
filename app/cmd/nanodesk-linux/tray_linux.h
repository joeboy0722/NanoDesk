#ifndef NANODESK_TRAY_LINUX_H
#define NANODESK_TRAY_LINUX_H

#ifdef __cplusplus
extern "C" {
#endif

int ND_TrayStart(const char* icon_name);
void ND_TrayStop(void);
void ND_TrayPoll(int* show_win, int* quit_app);

#ifdef __cplusplus
}
#endif

#endif
