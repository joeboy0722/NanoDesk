# 官方來源與雜湊驗證報告（SOURCE PROVENANCE）

- **下載與驗證日期**：2026-12-24

## 1. VirtualBox 7.2.24 (r175303) — Oracle 官方來源

| 項目 | 內容 |
| :--- | :--- |
| 官方下載頁面 | `https://www.virtualbox.org/` / `https://download.virtualbox.org/virtualbox/7.2.24/` |
| 最新穩定版確認 | `https://download.virtualbox.org/virtualbox/LATEST-STABLE.TXT` 回傳 `7.2.24` |
| 安裝檔下載 URL | `https://download.virtualbox.org/virtualbox/7.2.24/VirtualBox-7.2.24-175303-Win.exe` |
| 原始檔案大小 | `178,092,640` bytes |
| 本機計算 SHA-256 | `689CE8E01977EBBC083FF2B7BA330F827D96E4A2D571738EF7882EDF2A454BB5` |
| 官方 `SHA256SUMS` 記載 | `689ce8e01977ebbc083ff2b7ba330f827d96e4a2d571738ef7882edf2a454bb5` |
| 官方雜湊驗證結果 | **PASS（完全相符）** |
| 原始碼下載 URL | `https://download.virtualbox.org/virtualbox/7.2.24/VirtualBox-7.2.24.tar.bz2` |
| 原始碼檔案大小 | `256,241,842` bytes |
| 本機計算 SHA-256 | `5EDAF2571F419052470D2884EC38896867300B6314B2ACF752591854C07C82D8` |
| 官方 `SHA256SUMS` 記載 | `5edaf2571f419052470d2884ec38896867300b6314b2acf752591854c07c82d8` |
| 原始碼雜湊驗證結果 | **PASS（完全相符）** |
| 無安裝解包方式 | `VirtualBox-7.2.24-175303-Win.exe --extract --path ... --silent` 取得 `VirtualBox-7.2.24-r175303-MultiArch_amd64.msi`，再以 `msiexec.exe /a ... /qn TARGETDIR=...` 解包 |

## 2. usbip-win2 v.0.9.8.1 — GitHub 官方來源

| 項目 | 內容 |
| :--- | :--- |
| 官方 Releases 頁面 | `https://github.com/vadimgrn/usbip-win2/releases/tag/v.0.9.8.1` |
| Release Tag / 發布時間 | `v.0.9.8.1`（2026-09-27T06:16:23Z） |
| 安裝檔下載 URL | `https://github.com/vadimgrn/usbip-win2/releases/download/v.0.9.8.1/USBip-0.9.8.1-x64.exe` |
| 原始檔案大小 | `26,083,632` bytes |
| 本機計算 SHA-256 | `38CAD6D4432B52D5BB9409D9AD03B72FDFFC4ADA4CD3A48FBECA1A2752A8518A` |
| 官方 API `digest` | `sha256:38cad6d4432b52d5bb9409d9ad03b72fdffc4ada4cd3a48fbeca1a2752a8518a` |
| 官方雜湊驗證結果 | **PASS（完全相符）** |
| 原始碼下載 URL | `https://github.com/vadimgrn/usbip-win2/archive/refs/tags/v.0.9.8.1.zip` |
| 原始碼檔案大小 | `3,897,695` bytes |
| 本機計算 SHA-256 | `39FDC6D115E77897C042994DDF8B5843AD5BCC77469A786EBF41688949C8FE4B` |
| 無安裝解包方式 | 因封裝格式為 Inno Setup 7.0.0.3 (`innoextract 1.9` 不支援)，改使用可攜式開源工具 `innounp-2.zip`（來源：`https://github.com/jrathlev/InnoUnpacker-Windows-GUI/releases/download/ui_2_2_14/innounp-2.zip`，SHA-256 `078DDB005AA17E669F0B5545980BFF92200F7401418174172DCA0D75F9E5D8F0`，與官方 GitHub `digest` 相符）以 `innounp.exe -x -b -y` 無安裝解包 |

## 3. 解包後核心驅動清單與 SHA-256（原始未修改）

| 類別 | 檔案名稱 | 大小 (Bytes) | 本機 SHA-256 |
| :--- | :--- | ---: | :--- |
| Capture | `VBoxUSB.sys` | 188,968 | `015F76C5D2BD48012A41983F67C645B4905B93E7E1CF9136617FB8AB9FED708C` |
| Capture | `VBoxUSB.inf` | 2,944 | `01DB85862DD521042C95968A53823AC8DB66400AB19F399FE938274F62CB89B2` |
| Capture | `VBoxUSB.cat` | 12,011 | `292027C2F0E27BB97573DAD8DC3AB81840701DDC4E76D8B038FC75D479FB0F35` |
| Capture | `VBoxUSBMon.sys` | 204,432 | `50CB6AF6F2B95F09045D9F5E1D301143165C8C74563C7DE55BE9F900F9D712D0` |
| Capture | `VBoxUSBMon.inf` | 3,034 | `5226980D29B9C1783C85F6E3C32DA90D4511AE4A52287F54F6BA62583F51E7C2` |
| Capture | `VBoxUSBMon.cat` | 11,959 | `1808147C553B61700644DA2D2641CCA8992FB65E0C4680EFE6583E2E3729ECE0` |
| Emulation | `usbip2_ude.sys` | 157,200 | `ABD4FC43DCE40E027E4ACC884CBFE92433E026206F6565C5EE5284A39441169A` |
| Emulation | `usbip2_ude.inf` | 2,964 | `1AE9E8DC497929DE1A6BE1291AE1DCA6A19E7FD6C0351E8C266F65DD91F15073` |
| Emulation | `usbip2_ude.cat` | 11,404 | `84DD6CC5985857ADF1514A9EE202210FF3EE1384C9BE40FD49D6810E23E25F3A` |
| Emulation | `usbip2_filter.sys` | 61,928 | `B93A5FC3C23D56F9B49634742374E32F269E53F764CAA2D5FCB43E3259F7ECED` |
| Emulation | `usbip2_filter.inf` | 2,051 | `B7FE01B04793D2F83CF3407601F2C835F1A10C2618E32A52C8FDEF1DA6B79BFF` |
| Emulation | `usbip2_filter.cat` | 11,425 | `F259D60BDB5AD9D7A976418BFC9156B788DFCEC9B67C8D05D036EB03FB18FFE1` |

完整證據檔存於：[vbox-7.2.24-SHA256SUMS.txt](file:///d:/KVM/research/usb_redirect/evidence/vbox-7.2.24-SHA256SUMS.txt)、[usbip-win2-v.0.9.8.1-release.json](file:///d:/KVM/research/usb_redirect/evidence/usbip-win2-v.0.9.8.1-release.json)、[drivers-sha256.json](file:///d:/KVM/research/usb_redirect/evidence/drivers-sha256.json)。
