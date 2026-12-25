# -*- coding: utf-8 -*-
"""
VirtualBox 7.2.24 (r175303) VBoxUSB / VBoxUSBMon 來源與 RuntimeR0Drv Win64 授權掃描腳本。
修正說明：
1. 不僅以單純 "CDDL" 字串通過判定，嚴格區分：
   - EXPLICIT_SPDX_CDDL：明確標示 SPDX-License-Identifier 包含 CDDL-1.0
   - FULL_CDDL_NOTICE：無 SPDX，但含完整 VirtualBox CDDL 雙重授權聲明句型
   - UNCERTAIN：兩者皆無，須人工覆核
2. 涵蓋限制：本腳本以固定行號區間解析 src/VBox/Runtime/Makefile.kmk（第 3650-4020 行），
   未執行真實 kBuild 預處理器與條件巨集展開，亦未追蹤所有 C/C++ #include 遞迴相依標頭檔。
   因此完整建置相依性授權結論應標記為 CONDITIONAL，正式再散布前仍須複核完整建置日誌。
"""
import os
import re

BASE = r"d:\KVM\research\usb_redirect\downloads\vbox_src\VirtualBox-7.2.24"
OUT_PATH = r"d:\KVM\research\usb_redirect\evidence\vbox-7.2.24-cddl-scan.txt"


def classify_license(path):
    with open(path, "r", encoding="utf-8", errors="ignore") as f:
        head = f.read(3500)

    spdx_m = re.search(r"SPDX-License-Identifier:\s*(.+)", head)
    spdx = spdx_m.group(1).strip() if spdx_m else "NONE"
    if spdx != "NONE" and re.search(r"\bCDDL-1\.0\b", spdx):
        return "EXPLICIT_SPDX_CDDL", spdx

    norm = re.sub(r"\s+", " ", head)
    if (
        "Common Development and Distribution License Version 1.0 (CDDL)" in norm
        and "provisions of the CDDL are applicable instead of those of the GPL" in norm
    ):
        return "FULL_CDDL_NOTICE", spdx

    return "UNCERTAIN", spdx


def parse_runtime_r0_win64():
    mk_path = os.path.join(BASE, "src", "VBox", "Runtime", "Makefile.kmk")
    with open(mk_path, "r", encoding="utf-8", errors="ignore") as f:
        lines = f.readlines()

    targets = (
        "RuntimeR0Drv_SOURCES",
        "RuntimeR0Drv_SOURCES.amd64",
        "RuntimeR0Drv_SOURCES.win",
        "RuntimeR0Drv_SOURCES.win.amd64",
    )
    files = []
    collecting = False
    for ln in lines[3650:4020]:
        s = ln.strip()
        if any(s.startswith(t) for t in targets) and not any(
            x in s for x in (".x86", ".arm64", ".sparc", ".linux", ".darwin", ".solaris", ".freebsd", ".os2")
        ):
            collecting = True
            rhs = s.split("=", 1)[1].strip() if "=" in s else ""
            for tok in rhs.replace("\\", " ").split():
                tok = tok.strip(",)")
                if "." in tok and not tok.startswith("$"):
                    files.append(tok)
            if not s.endswith("\\"):
                collecting = False
            continue
        if collecting:
            for tok in s.replace("\\", " ").split():
                tok = tok.strip(",)")
                if "." in tok and not tok.startswith("$") and not tok.startswith("#"):
                    files.append(tok)
            if not s.endswith("\\"):
                collecting = False
    return sorted(set(files))


def main():
    lines_out = []
    lines_out.append("=== 涵蓋限制聲明 ===")
    lines_out.append("本掃描僅解析 src/VBox/Runtime/Makefile.kmk 第 3650-4020 行靜態清單與檔頭聲明，")
    lines_out.append("未執行 kBuild 真實建置展開，正式再散布前須複核完整建置依賴（狀態：CONDITIONAL）。")
    lines_out.append("")

    usb_win_files = [
        "src/VBox/HostDrivers/VBoxUSB/Makefile.kmk",
        "src/VBox/HostDrivers/VBoxUSB/win/Makefile.kmk",
        "src/VBox/HostDrivers/VBoxUSB/USBFilter.cpp",
        "src/VBox/HostDrivers/VBoxUSB/VBoxUSBFilterMgr.cpp",
        "src/VBox/HostDrivers/VBoxUSB/VBoxUSBFilterMgr.h",
        "src/VBox/HostDrivers/VBoxUSB/win/usbd/usbd.def",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUSB.inf",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbCmn.h",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbDev.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbDev.h",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbDev.rc",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbPnP.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbPnP.h",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbPwr.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbPwr.h",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbRt.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/dev/VBoxUsbRt.h",
        "src/VBox/HostDrivers/VBoxUSB/win/mon/VBoxUSBMon.inf",
        "src/VBox/HostDrivers/VBoxUSB/win/mon/VBoxUsbFlt.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/mon/VBoxUsbFlt.h",
        "src/VBox/HostDrivers/VBoxUSB/win/mon/VBoxUsbHook.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/mon/VBoxUsbHook.h",
        "src/VBox/HostDrivers/VBoxUSB/win/mon/VBoxUsbMon.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/mon/VBoxUsbMon.h",
        "src/VBox/HostDrivers/VBoxUSB/win/mon/VBoxUsbMon.rc",
        "src/VBox/HostDrivers/VBoxUSB/win/cmn/VBoxDrvTool.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/cmn/VBoxDrvTool.h",
        "src/VBox/HostDrivers/VBoxUSB/win/cmn/VBoxUsbIdc.h",
        "src/VBox/HostDrivers/VBoxUSB/win/cmn/VBoxUsbTool.cpp",
        "src/VBox/HostDrivers/VBoxUSB/win/cmn/VBoxUsbTool.h",
        "include/VBox/usblib-win.h",
        "include/VBox/usblib.h",
        "include/VBox/usb.h",
        "include/VBox/usbfilter.h",
    ]

    counts = {"EXPLICIT_SPDX_CDDL": 0, "FULL_CDDL_NOTICE": 0, "UNCERTAIN": 0, "MISSING": 0}

    lines_out.append("=== 1. VBoxUSB & VBoxUSBMon (Windows) ===")
    for rel in usb_win_files:
        p = os.path.join(BASE, rel.replace("/", os.sep))
        cat, spdx = classify_license(p)
        counts[cat] += 1
        lines_out.append(f"[{cat:18s}] {spdx:28s} | {rel}")

    lines_out.append("")
    lines_out.append("=== 2. RuntimeR0Drv (Windows x64 Makefile.kmk L3650-4020) ===")
    rt_files = parse_runtime_r0_win64()
    for rel in rt_files:
        p = os.path.join(BASE, "src", "VBox", "Runtime", rel.replace("/", os.sep))
        if not os.path.exists(p):
            counts["MISSING"] += 1
            lines_out.append(f"[{'MISSING':18s}] {'N/A':28s} | src/VBox/Runtime/{rel}")
            continue
        cat, spdx = classify_license(p)
        counts[cat] += 1
        lines_out.append(f"[{cat:18s}] {spdx:28s} | src/VBox/Runtime/{rel}")

    lines_out.append("")
    lines_out.append("=== 3. 彙總統計 ===")
    for k, v in counts.items():
        lines_out.append(f"{k}: {v}")

    with open(OUT_PATH, "w", encoding="utf-8") as f:
        f.write("\n".join(lines_out) + "\n")
    print("SUMMARY:", counts)


if __name__ == "__main__":
    main()
