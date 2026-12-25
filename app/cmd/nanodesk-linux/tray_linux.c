//go:build linux && !android && cgo

#include "tray_linux.h"
#include <dlfcn.h>
#include <pthread.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

// Minimal GLib/GTK3/AppIndicator3 ABI via dlopen (zero compile-time headers or link deps)
typedef void* gpointer;
typedef unsigned long gulong;
typedef int gboolean;

static struct {
    void* libgtk;
    void* libind;
    void* libgob;
    pthread_t thr;
    int running;
    atomic_int ready;
    atomic_int ok;
    atomic_int show_req;
    atomic_int quit_req;
    char icon_name[256];

    gboolean (*gtk_init_check)(int*, char***);
    void (*gtk_main)(void);
    void (*gtk_main_quit)(void);
    void* (*gtk_menu_new)(void);
    void* (*gtk_menu_item_new_with_label)(const char*);
    void (*gtk_menu_shell_append)(void*, void*);
    void (*gtk_widget_show_all)(void*);
    gulong (*g_signal_connect_data)(gpointer, const char*, void*, gpointer, void*, int);
    gboolean (*g_idle_add)(gboolean (*)(gpointer), gpointer);
    void* (*app_indicator_new)(const char*, const char*, int);
    void (*app_indicator_set_status)(void*, int);
    void (*app_indicator_set_menu)(void*, void*);
    void (*app_indicator_set_icon_full)(void*, const char*, const char*);
} t;

static void on_show_clicked(void* item, gpointer data) {
    (void)item; (void)data;
    atomic_store(&t.show_req, 1);
}

static void on_quit_clicked(void* item, gpointer data) {
    (void)item; (void)data;
    atomic_store(&t.quit_req, 1);
}

static gboolean quit_idle_cb(gpointer data) {
    (void)data;
    if (t.gtk_main_quit) t.gtk_main_quit();
    return 0;
}

static void* tray_thread(void* arg) {
    (void)arg;
    int argc = 0;
    char** argv = NULL;
    if (!t.gtk_init_check(&argc, &argv)) {
        atomic_store(&t.ok, 0);
        atomic_store(&t.ready, 1);
        return NULL;
    }

    // APP_INDICATOR_CATEGORY_APPLICATION_STATUS = 0, STATUS_ACTIVE = 1
    void* ind = t.app_indicator_new("nanodesk-linux", t.icon_name[0] ? t.icon_name : "network-workgroup", 0);
    if (!ind) {
        atomic_store(&t.ok, 0);
        atomic_store(&t.ready, 1);
        return NULL;
    }
    if (t.app_indicator_set_icon_full && t.icon_name[0]) {
        t.app_indicator_set_icon_full(ind, t.icon_name, "NanoDesk");
    }

    void* menu = t.gtk_menu_new();
    void* itemShow = t.gtk_menu_item_new_with_label("顯示視窗");
    void* itemQuit = t.gtk_menu_item_new_with_label("完整退出");
    t.g_signal_connect_data(itemShow, "activate", (void*)on_show_clicked, NULL, NULL, 0);
    t.g_signal_connect_data(itemQuit, "activate", (void*)on_quit_clicked, NULL, NULL, 0);
    t.gtk_menu_shell_append(menu, itemShow);
    t.gtk_menu_shell_append(menu, itemQuit);
    t.gtk_widget_show_all(menu);

    t.app_indicator_set_status(ind, 1);
    t.app_indicator_set_menu(ind, menu);

    atomic_store(&t.ok, 1);
    atomic_store(&t.ready, 1);
    t.gtk_main();
    return NULL;
}

int ND_TrayStart(const char* icon_name) {
    if (t.running) return atomic_load(&t.ok);
    memset(&t, 0, sizeof(t));
    if (icon_name && icon_name[0]) {
        snprintf(t.icon_name, sizeof(t.icon_name), "%s", icon_name);
    }

    t.libgtk = dlopen("libgtk-3.so.0", RTLD_LAZY | RTLD_LOCAL);
    t.libind = dlopen("libayatana-appindicator3.so.1", RTLD_LAZY | RTLD_LOCAL);
    if (!t.libind) t.libind = dlopen("libappindicator3.so.1", RTLD_LAZY | RTLD_LOCAL);
    t.libgob = dlopen("libgobject-2.0.so.0", RTLD_LAZY | RTLD_LOCAL);

    if (!t.libgtk || !t.libind || !t.libgob) {
        if (t.libind) dlclose(t.libind);
        if (t.libgtk) dlclose(t.libgtk);
        if (t.libgob) dlclose(t.libgob);
        t.libind = t.libgtk = t.libgob = NULL;
        return 0;
    }

    t.gtk_init_check = (gboolean (*)(int*, char***))dlsym(t.libgtk, "gtk_init_check");
    t.gtk_main = (void (*)(void))dlsym(t.libgtk, "gtk_main");
    t.gtk_main_quit = (void (*)(void))dlsym(t.libgtk, "gtk_main_quit");
    t.gtk_menu_new = (void* (*)(void))dlsym(t.libgtk, "gtk_menu_new");
    t.gtk_menu_item_new_with_label = (void* (*)(const char*))dlsym(t.libgtk, "gtk_menu_item_new_with_label");
    t.gtk_menu_shell_append = (void (*)(void*, void*))dlsym(t.libgtk, "gtk_menu_shell_append");
    t.gtk_widget_show_all = (void (*)(void*))dlsym(t.libgtk, "gtk_widget_show_all");
    t.g_signal_connect_data = (gulong (*)(gpointer, const char*, void*, gpointer, void*, int))dlsym(t.libgob, "g_signal_connect_data");
    t.g_idle_add = (gboolean (*)(gboolean (*)(gpointer), gpointer))dlsym(t.libgob, "g_idle_add");
    t.app_indicator_new = (void* (*)(const char*, const char*, int))dlsym(t.libind, "app_indicator_new");
    t.app_indicator_set_status = (void (*)(void*, int))dlsym(t.libind, "app_indicator_set_status");
    t.app_indicator_set_menu = (void (*)(void*, void*))dlsym(t.libind, "app_indicator_set_menu");
    t.app_indicator_set_icon_full = (void (*)(void*, const char*, const char*))dlsym(t.libind, "app_indicator_set_icon_full");

    if (!t.gtk_init_check || !t.gtk_main || !t.gtk_main_quit || !t.gtk_menu_new ||
        !t.gtk_menu_item_new_with_label || !t.gtk_menu_shell_append || !t.gtk_widget_show_all ||
        !t.g_signal_connect_data || !t.g_idle_add || !t.app_indicator_new ||
        !t.app_indicator_set_status || !t.app_indicator_set_menu) {
        dlclose(t.libind); dlclose(t.libgtk); dlclose(t.libgob);
        t.libind = t.libgtk = t.libgob = NULL;
        return 0;
    }

    t.running = 1;
    if (pthread_create(&t.thr, NULL, tray_thread, NULL) != 0) {
        t.running = 0;
        return 0;
    }
    while (!atomic_load(&t.ready)) {
        usleep(5000);
    }
    return atomic_load(&t.ok);
}

void ND_TrayStop(void) {
    if (!t.running) return;
    if (atomic_load(&t.ok) && t.g_idle_add) {
        t.g_idle_add(quit_idle_cb, NULL);
    }
    pthread_join(t.thr, NULL);
    t.running = 0;
    if (t.libind) dlclose(t.libind);
    if (t.libgtk) dlclose(t.libgtk);
    if (t.libgob) dlclose(t.libgob);
    t.libind = t.libgtk = t.libgob = NULL;
}

void ND_TrayPoll(int* show_win, int* quit_app) {
    if (show_win) *show_win = atomic_exchange(&t.show_req, 0);
    if (quit_app) *quit_app = atomic_exchange(&t.quit_req, 0);
}
