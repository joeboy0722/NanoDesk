// 獨立 MSVC x64 ABI 基準驗證工具：直接以官方 C/C++ Header 計算 sizeof、offsetof 與 CTL_CODE。
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <winioctl.h>
#include <cstddef>
#include <cstdint>
#include <cstdio>

// 1. 直接引入 usbip-win2 官方 Header
#include "include/usbip/vhci.h"

// 2. 直接引入 VirtualBox 官方 Header（需定義 RT_OS_WINDOWS 與 IN_RING3）
#define RT_OS_WINDOWS
#define IN_RING3
#include <VBox/usblib-win.h>
#include <VBox/usbfilter.h>

int main() {
    std::printf("=== MSVC x64 ABI REFERENCE (Official Headers) ===\n\n");

    std::printf("[usbip-win2 v.0.9.8.1: include/usbip/vhci.h]\n");
    std::printf("IOCTL_PLUGIN_HARDWARE          = 0x%08lX\n", (unsigned long)usbip::vhci::ioctl::PLUGIN_HARDWARE);
    std::printf("IOCTL_PLUGOUT_HARDWARE         = 0x%08lX\n", (unsigned long)usbip::vhci::ioctl::PLUGOUT_HARDWARE);
    std::printf("IOCTL_GET_IMPORTED_DEVICES     = 0x%08lX\n", (unsigned long)usbip::vhci::ioctl::GET_IMPORTED_DEVICES);
    std::printf("IOCTL_SET_PERSISTENT           = 0x%08lX\n", (unsigned long)usbip::vhci::ioctl::SET_PERSISTENT);
    std::printf("IOCTL_GET_PERSISTENT           = 0x%08lX\n", (unsigned long)usbip::vhci::ioctl::GET_PERSISTENT);
    std::printf("IOCTL_STOP_ATTACH_ATTEMPTS     = 0x%08lX\n", (unsigned long)usbip::vhci::ioctl::STOP_ATTACH_ATTEMPTS);
    std::printf("IOCTL_PLUGIN_HARDWARE_ONCE     = 0x%08lX\n", (unsigned long)usbip::vhci::ioctl::PLUGIN_HARDWARE_ONCE);
    std::printf("sizeof(plugin_hardware)        = %zu, align = %zu\n", sizeof(usbip::vhci::ioctl::plugin_hardware), alignof(usbip::vhci::ioctl::plugin_hardware));
    std::printf("offsetof(plugin_hardware, busid)      = %zu\n", offsetof(usbip::vhci::ioctl::plugin_hardware, busid));
    std::printf("offsetof(plugin_hardware, host)       = %zu\n", offsetof(usbip::vhci::ioctl::plugin_hardware, host));
    std::printf("offsetof(plugin_hardware, serial)     = %zu\n", offsetof(usbip::vhci::ioctl::plugin_hardware, serial));
    std::printf("offsetof(plugin_hardware, wsk_events) = %zu\n", offsetof(usbip::vhci::ioctl::plugin_hardware, wsk_events));
    std::printf("sizeof(plugout_hardware)       = %zu, align = %zu\n", sizeof(usbip::vhci::ioctl::plugout_hardware), alignof(usbip::vhci::ioctl::plugout_hardware));
    std::printf("sizeof(stop_attach_attempts)   = %zu, align = %zu\n", sizeof(usbip::vhci::ioctl::stop_attach_attempts), alignof(usbip::vhci::ioctl::stop_attach_attempts));
    std::printf("offsetof(stop_attach_attempts, busid) = %zu\n", offsetof(usbip::vhci::ioctl::stop_attach_attempts, busid));
    std::printf("offsetof(stop_attach_attempts, host)  = %zu\n", offsetof(usbip::vhci::ioctl::stop_attach_attempts, host));
    std::printf("offsetof(stop_attach_attempts, count) = %zu\n", offsetof(usbip::vhci::ioctl::stop_attach_attempts, count));
    std::printf("sizeof(imported_device)        = %zu, align = %zu\n", sizeof(usbip::vhci::imported_device), alignof(usbip::vhci::imported_device));
    std::printf("offsetof(imported_device, devid)      = %zu\n", offsetof(usbip::vhci::imported_device, devid));
    std::printf("offsetof(imported_device, wsk_events) = %zu\n", offsetof(usbip::vhci::imported_device, wsk_events));
    std::printf("sizeof(get_imported_devices)   = %zu, offsetof(devices) = %zu\n", sizeof(usbip::vhci::ioctl::get_imported_devices), usbip::vhci::ioctl::get_imported_devices_size(0));

    std::printf("\n[VirtualBox 7.2.24: include/VBox/usblib-win.h & usbfilter.h]\n");
    std::printf("SUPUSBFLT_IOCTL_GET_NUM_DEVICES = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_GET_NUM_DEVICES);
    std::printf("SUPUSBFLT_IOCTL_USB_CHANGE      = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_USB_CHANGE);
    std::printf("SUPUSBFLT_IOCTL_DISABLE_CAPTURE = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_DISABLE_CAPTURE);
    std::printf("SUPUSBFLT_IOCTL_ENABLE_CAPTURE  = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_ENABLE_CAPTURE);
    std::printf("SUPUSBFLT_IOCTL_IGNORE_DEVICE   = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_IGNORE_DEVICE);
    std::printf("SUPUSBFLT_IOCTL_GET_VERSION     = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_GET_VERSION);
    std::printf("SUPUSBFLT_IOCTL_ADD_FILTER      = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_ADD_FILTER);
    std::printf("SUPUSBFLT_IOCTL_REMOVE_FILTER   = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_REMOVE_FILTER);
    std::printf("SUPUSBFLT_IOCTL_CAPTURE_DEVICE  = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_CAPTURE_DEVICE);
    std::printf("SUPUSBFLT_IOCTL_RELEASE_DEVICE  = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_RELEASE_DEVICE);
    std::printf("SUPUSBFLT_IOCTL_RUN_FILTERS     = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_RUN_FILTERS);
    std::printf("SUPUSBFLT_IOCTL_GET_DEVICE      = 0x%08lX\n", (unsigned long)SUPUSBFLT_IOCTL_GET_DEVICE);
    std::printf("SUPUSB_IOCTL_TEST               = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_TEST);
    std::printf("SUPUSB_IOCTL_GET_DEVICE         = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_GET_DEVICE);
    std::printf("SUPUSB_IOCTL_SEND_URB           = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_SEND_URB);
    std::printf("SUPUSB_IOCTL_USB_RESET          = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_USB_RESET);
    std::printf("SUPUSB_IOCTL_USB_SELECT_INTERFACE = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_USB_SELECT_INTERFACE);
    std::printf("SUPUSB_IOCTL_USB_SET_CONFIG     = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_USB_SET_CONFIG);
    std::printf("SUPUSB_IOCTL_USB_CLAIM_DEVICE   = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_USB_CLAIM_DEVICE);
    std::printf("SUPUSB_IOCTL_USB_RELEASE_DEVICE = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_USB_RELEASE_DEVICE);
    std::printf("SUPUSB_IOCTL_IS_OPERATIONAL     = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_IS_OPERATIONAL);
    std::printf("SUPUSB_IOCTL_USB_CLEAR_ENDPOINT = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_USB_CLEAR_ENDPOINT);
    std::printf("SUPUSB_IOCTL_GET_VERSION        = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_GET_VERSION);
    std::printf("SUPUSB_IOCTL_USB_ABORT_ENDPOINT = 0x%08lX\n", (unsigned long)SUPUSB_IOCTL_USB_ABORT_ENDPOINT);

    std::printf("sizeof(USBSUP_GETDEV)           = %zu, offsetof(hDevice) = %zu\n", sizeof(USBSUP_GETDEV), offsetof(USBSUP_GETDEV, hDevice));
    std::printf("sizeof(USBSUP_GETDEV_MON)       = %zu, offsetof(enmState) = %zu\n", sizeof(USBSUP_GETDEV_MON), offsetof(USBSUP_GETDEV_MON, enmState));
    std::printf("sizeof(USBSUP_VERSION)          = %zu\n", sizeof(USBSUP_VERSION));
    std::printf("sizeof(USBSUP_FLTADDOUT)        = %zu, offsetof(rc) = %zu\n", sizeof(USBSUP_FLTADDOUT), offsetof(USBSUP_FLTADDOUT, rc));
    std::printf("sizeof(USBSUP_CAPTURE)          = %zu\n", sizeof(USBSUP_CAPTURE));
    std::printf("sizeof(USBSUP_CLAIMDEV)         = %zu\n", sizeof(USBSUP_CLAIMDEV));
    std::printf("sizeof(USBSUP_GETNUMDEV)        = %zu\n", sizeof(USBSUP_GETNUMDEV));
    std::printf("sizeof(USBSUP_USB_CHANGE)       = %zu, offsetof(cUSBStateChange) = %zu\n", sizeof(USBSUP_USB_CHANGE), offsetof(USBSUP_USB_CHANGE, cUSBStateChange));
    std::printf("sizeof(USBSUP_SET_CONFIG)       = %zu\n", sizeof(USBSUP_SET_CONFIG));
    std::printf("sizeof(USBSUP_SELECT_INTERFACE) = %zu\n", sizeof(USBSUP_SELECT_INTERFACE));
    std::printf("sizeof(USBSUP_CLEAR_ENDPOINT)   = %zu\n", sizeof(USBSUP_CLEAR_ENDPOINT));
    std::printf("sizeof(USBSUP_ISOCPKT)          = %zu\n", sizeof(USBSUP_ISOCPKT));
    std::printf("sizeof(USBSUP_URB)              = %zu\n", sizeof(USBSUP_URB));
    std::printf("offsetof(USBSUP_URB, error)     = %zu\n", offsetof(USBSUP_URB, error));
    std::printf("offsetof(USBSUP_URB, len)       = %zu\n", offsetof(USBSUP_URB, len));
    std::printf("offsetof(USBSUP_URB, buf)       = %zu\n", offsetof(USBSUP_URB, buf));
    std::printf("offsetof(USBSUP_URB, numIsoPkts)= %zu\n", offsetof(USBSUP_URB, numIsoPkts));
    std::printf("offsetof(USBSUP_URB, aIsoPkts)  = %zu\n", offsetof(USBSUP_URB, aIsoPkts));
    std::printf("sizeof(USBSUP_DEVID)            = %zu, offsetof(DrvKeyName) = %zu\n", sizeof(USBSUP_DEVID), offsetof(USBSUP_DEVID, DrvKeyName));
    std::printf("sizeof(USBFILTER)               = %zu, align = %zu\n", sizeof(USBFILTER), alignof(USBFILTER));
    std::printf("offsetof(USBFILTER, u32Magic)   = %zu\n", offsetof(USBFILTER, u32Magic));
    std::printf("offsetof(USBFILTER, enmType)    = %zu\n", offsetof(USBFILTER, enmType));
    std::printf("offsetof(USBFILTER, aFields)    = %zu, sizeof(aFields) = %zu\n", offsetof(USBFILTER, aFields), sizeof(((USBFILTER*)nullptr)->aFields));
    std::printf("offsetof(USBFILTER, offCurEnd)  = %zu\n", offsetof(USBFILTER, offCurEnd));
    std::printf("offsetof(USBFILTER, achStrTab)  = %zu\n", offsetof(USBFILTER, achStrTab));
    std::printf("USBFILTER_MAGIC                 = 0x%08lX\n", (unsigned long)USBFILTER_MAGIC);
    return 0;
}
