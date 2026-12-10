# ARK Studio Mobile Store Release & Compliance Checklist (Overseas + China Mainland)
# iOS / Android 应用市场上架与备案全流程清单（海外 + 中国大陆同步）

> **Scope**: Google Play (Overseas), China Mainland Android App Stores (Huawei / Xiaomi / OPPO / vivo / Honor / 应用宝), and Apple App Store (Overseas + China Mainland).  
> **Branch**: `feat/mobile-store-and-ios` (isolated from `main`).

---

## 0. 人类侧前置准备（必须尽早并行启动，耗时 2~6 周）

以下外部资质与账号依赖无法由代码自动完成，建议按优先级立即启动：

| # | 事项 | 适用渠道 | 预计周期 | 关键注意事项 |
| --- | --- | --- | --- | --- |
| 0.1 | **企业主体 + 邓白氏编码（D-U-N-S）** | Apple Developer 企业/组织账号、国内安卓商店、工信部 App 备案 | 1~2 周 | 中国大陆工信部 App 备案与主流安卓商店（华为/小米/OPPO/vivo/应用宝）均强烈建议以企业主体主体申请；同时申请免费 D-U-N-S 用于 Apple Developer 组织账号 |
| 0.2 | **正式发布签名 Keystore（Android）** | Google Play + 全部国内安卓商店 | 立即 | **绝对禁止使用 `debug.keystore`！** 使用下方命令生成独立 `ark-store-release.jks`，离线冷备份至两处安全介质；国内 App 备案需要提前登记该证书的 **MD5 / SHA-1 / SHA-256 指纹与公钥** |
| 0.3 | **域名与公开法务页托管** | 全部商店 + 备案 | 1~3 天 | 将 `docs/mobile-release/PRIVACY_POLICY.md` 与 `TERMS_OF_SERVICE.md` 替换为真实主体与联系邮箱后，发布至 `https://masteryip.github.io/ark-studio-site/privacy/` 与 `/terms/`（或自有已备案 HTTPS 域名，国内备案要求域名与主体一致） |
| 0.4 | **工信部 App ICP 备案** | App Store 中国大陆区 + 全部国内安卓商店 | 2~4 周 | 通过接入商（阿里云/腾讯云等）提交，需提供：主体营业执照、法人/负责人实名核验、App 名称 `ARK Studio`、包名 `com.masteryip.arkstudio`、**Android 正式证书公钥与 MD5/SHA-1**、**iOS Bundle ID `com.masteryip.arkstudio`** 与公钥信息；备案通过后拿到 `XICP备XXXXXXXX号-XA` |
| 0.5 | **计算机软件著作权（软著）** | 国内安卓商店（华为/应用宝/小米等部分审核要求） | 3~6 周（加急可缩短） | 建议同步启动，避免国内安卓商店审核因缺软著或电子版权认证卡住 |
| 0.6 | **开发者账号注册** | Apple Developer ($99/年)、Google Play ($25 一次性)、华为/小米/OPPO/vivo/荣耀/应用宝 | 1~2 周 | Google Play 新个人账号有「12 名测试者连续 14 天封闭测试」门槛；**组织账号（需 D-U-N-S）可豁免 14 天封闭测试** |
| 0.7 | **macOS / Xcode 签名构建环境** | iOS TestFlight & App Store | 按需 | 可用本地 Mac（Xcode 15+）或 GitHub Actions `macos-14` runner + App Store Connect API Key（`.p8`）自动化签名上传 |

### 0.2 生成 Android 正式 Release Keystore 与提取备案指纹

```bash
# 1. 生成 4096-bit RSA 正式发布签名密钥库（妥善保存密码与 .jks 文件，切勿提交到 Git！）
keytool -genkeypair -v \
  -keystore ark-store-release.jks \
  -alias ark_release \
  -keyalg RSA -keysize 4096 -validity 10000 \
  -dname "CN=ARK Studio, O=YourCompany, L=City, ST=Province, C=CN"

# 2. 提取 MD5 / SHA-1 / SHA-256（用于工信部 App 备案与国内安卓商店）
keytool -list -v -keystore ark-store-release.jks -alias ark_release

# 3. 提取 PEM 公钥（工信部 App 备案部分接入商需要完整公钥字符串）
keytool -export -rfc -keystore ark-store-release.jks -alias ark_release -file ark_release_cert.pem
openssl x509 -pubkey -noout -in ark_release_cert.pem
```

---

## 1. Android 渠道构建与合规验证（已完成工程拆分）

本分支已将 Android 拆分为两个 Gradle `distribution` flavor：
- **`direct` 渠道**（GitHub Release / 自托管 `/download` 分发）：保留 `shared/update` 与 `REQUEST_INSTALL_PACKAGES`，支持应用内自动更新。
- **`store` 渠道**（Google Play & 国内安卓商店分发）：
  - 彻底剥离 `shared/update`、`REQUEST_INSTALL_PACKAGES` 及 `InstallReceiver`（`verify_consistency.sh` 与 `build_store_release.sh` 自动校验合并 Manifest 零残留）。
  - 首次启动强制弹出 `PrivacyConsent` 隐私政策与服务协议弹窗；同意前**零网络请求、零 WorkManager、零标识符访问**。
  - `Accounts.java` 在 `store` 渠道禁用 `Settings.Secure.ANDROID_ID` 读取，改用同意后生成的随机应用内 UUID。
  - 提供商店版「关于与合规」（`src/store/.../UpdateActivity.java`），包含隐私政策/服务协议外链、工信部备案号展示（`-ParkIcpFiling=...`）、个人信息与第三方 SDK 清单，以及「一键清除本地数据并撤回同意」。

### 1.1 一键构建 Google Play AAB 与国内安卓商店 Release APK

```bash
export ARK_ANDROID_RELEASE_KEYSTORE="/secure/path/ark-store-release.jks"
export ARK_ANDROID_RELEASE_KEYSTORE_PASSWORD="..."
export ARK_ANDROID_RELEASE_KEY_ALIAS="ark_release"
export ARK_ANDROID_RELEASE_KEY_PASSWORD="..."

# Google Play 要求 Target SDK 35+；国内商店需注入工信部备案号
export ARK_COMPILE_SDK=35
export ARK_TARGET_SDK=35
export ARK_STORE_MINIFY=true
export ARK_ICP_FILING="粤ICP备XXXXXXXX号-1A"   # 拿到备案号后填写；纯海外可留空
export ARK_PRIVACY_URL="https://masteryip.github.io/ark-studio-site/privacy/"
export ARK_TERMS_URL="https://masteryip.github.io/ark-studio-site/terms/"

bash ark_studio/android/scripts/build_store_release.sh
```

产出物：
- Google Play：`ark_studio/android/app/build/outputs/bundle/storeRelease/app-store-release.aab`
- 中国大陆安卓商店：`ark_studio/android/app/build/outputs/apk/store/release/app-store-release.apk`

### 1.2 Google Play Console 提审要点
1. **Play App Signing**：开启 Google Play App Signing，上传 `.aab`（自动保留上传密钥签名）。
2. **Data Safety（数据安全表单）**：
   - Does your app collect or share any of the required user data types? → **No**（开发者不收集/不共享；所有数据仅发往用户自托管服务端）。
   - Is all of the user data collected by your app encrypted in transit? → **Yes**（支持 HTTPS；并说明用户可自行配置内网自托管服务端）。
3. **App Access（审核测试账号）**：
   - 因本应用连接自托管服务端，务必在「App Access」提供一台**可公开 HTTPS 访问的只读演示 ARK Studio 实例**（演示 URL + 测试用户名/密码，含若干示例项目、任务与图谱节点），避免因审核员无法进入主界面被拒。
4. **敏感权限说明**：
   - `CAMERA`：仅用于扫描配对二维码。
   - `POST_NOTIFICATIONS`：用于工作台审阅与回复提醒。
   - `REQUEST_INSTALL_PACKAGES`：**已彻底移除**（无需填写高危权限声明）。

### 1.3 中国大陆安卓商店提审要点（华为 / 小米 / OPPO / vivo / 荣耀 / 应用宝）
1. 上传 `app-store-release.apk`（必须由已备案的正式 Keystore 签名，不可用 Google Play 二次签名包直接传国内商店）。
2. 审核前确认：
   - 首次冷启动弹窗清晰展示《隐私政策》与《服务协议》可点击链接，默认不勾选同意，点击「不同意并退出」直接退出不弹死循环。
   - 同意前抓包验证 **0 网络请求**，且未调用 `getAndroidId` / `getDeviceId` / `getInstalledPackages`。
   - 「关于与合规」页清晰展示工信部备案号（`ARK_ICP_FILING`）、个人信息清单与「清除本地数据并撤回同意」入口。
3. 准备演示账号与录屏：国内机审/人审同样需要可登录的 HTTPS 演示服务器与测试账号。

---

## 2. iOS App Store（海外 + 中国大陆）构建与提审清单

本分支在 `ark_studio/ios/` 提供了零第三方依赖的 Swift + SwiftUI Phase-1 原生工程脚手架（`Package.swift` + `project.yml` + `PrivacyInfo.xcprivacy`）：

### 2.1 在 macOS 上生成 Xcode 工程并运行测试

```bash
cd ark_studio/ios

# 1. 运行纯 Swift 协议层单元测试（ServerUrl / PairingLink / ServerIdentity P-256 验签）
swift test

# 2. 使用 XcodeGen 生成 .xcodeproj（brew install xcodegen）
xcodegen generate

# 3. 打开 Xcode 配置 Signing Team (Bundle ID: com.masteryip.arkstudio) 并 Archive 上传 TestFlight
open ARKStudio.xcodeproj
```

### 2.2 Apple App Store 审核避坑清单（重点！）
1. **Guideline 4.2（Minimum Functionality / 防止被判纯 Web 套壳）**：
   - Phase-1 脚手架已内置原生首屏（隐私合规门禁、多服务器管理列表、Keychain 安全令牌存储、`CryptoKit` P-256 服务端身份验签、`AVFoundation` 原生扫码配对 + Cloudflare Tunnel 二次确认轮询、原生合规与数据清除页）+ `WKWebView` 完整工作台（`WKHTTPCookieStore` 注入 `HttpOnly` `ark_mobile` Cookie）。
   - 若审核员对 Web 工作台原生度提出反馈，可在 Phase-2 增量将首页 Feed、审阅卡片与会话流迁移为纯 SwiftUI 原生视图（复用同一套 `ArkApiClient` 与协议核心）。
2. **Guideline 2.1（App Completeness & 自托管演示账号）**：
   - 在 App Store Connect **App Review Information → Sign-in required** 中填写可公网 HTTPS 访问的演示服务端地址、演示账号与密码，并在 Review Notes 中清晰说明「ARK Studio is a client for self-hosted ARK Studio workspaces; reviewers can sign in with the provided demo server or tap Demo Server」。
3. **App Privacy & `PrivacyInfo.xcprivacy`**：
   - 工程已内置 `ark_studio/ios/ARKStudioApp/Resources/PrivacyInfo.xcprivacy`（声明 `NSPrivacyTracking = false`、`NSPrivacyAccessedAPICategoryUserDefaults` reason `CA92.1`）。
   - App Store Connect「App Privacy」选择 **Data Not Collected**（无广告、无埋点、无第三方 SDK）。
4. **ATS（App Transport Security）说明**：
   - `Info.plist` 配置 `NSAllowsLocalNetworking = true`（允许内网局域网 `http://` 自托管服务器，无需开启全局 `NSAllowsArbitraryLoads`，极大降低 App Store 审核阻力）。
5. **中国大陆区 App Store 特别要求**：
   - 在 App Store Connect 的 **App 信息 → 备案号** 填入工信部核发的 App ICP 备案号（需与 `com.masteryip.arkstudio` Bundle ID 匹配）；在拿到备案号前，可先勾选「除中国大陆以外的 174 个国家/地区」首发海外，备案通过后再一键勾选中国大陆区上线。

---

## 3. 上架素材包清单（双端通用）

- [ ] App Icon：`1024×1024` 无透明通道 PNG（iOS） + `512×512`（Google Play & 国内商店） + `1024×500` Feature Graphic（Google Play）
- [ ] 中英文应用名称、副标题（30 字内）、简短描述（80 字内）、完整介绍（4000 字内，强调「自托管研究与工程协作工作台」）
- [ ] 真机截图（中英各一套）：
  - iOS：6.9"（iPhone 16 Pro Max `1320×2868`）+ 6.5"（`1284×2778`）各 4~6 张
  - Android：手机竖屏 `1080×1920`（4~6 张）
- [ ] 公开 HTTPS 隐私政策页 & 服务协议页（替换 `PRIVACY_POLICY.md` / `TERMS_OF_SERVICE.md` 中的主体与邮箱占位符）
- [ ] 稳定在线的公网 HTTPS 演示 ARK Studio 服务端（专供 Apple / Google / 国内商店审核员体验）
