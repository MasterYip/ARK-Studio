# ARK Studio Mobile Privacy Policy / 隐私政策

**Effective Date / 生效日期**: 2026-12-09  
**Applicable Apps / 适用应用**: ARK Studio for Android (`com.masteryip.arkstudio`, Store & Direct editions) and ARK Studio for iOS (`com.masteryip.arkstudio`)  
**Developer / 运营主体**: `[FILL_LEGAL_ENTITY_NAME / 填写企业或开发者主体名称]`  
**Contact / 联系方式**: `[FILL_PRIVACY_CONTACT_EMAIL / 填写隐私合规联系邮箱]`

---

## 第一部分：隐私政策（中文）

### 1. 引言与架构说明
ARK Studio 是一款面向**自托管（Self-Hosted）**研究与工程协作服务端（ARK Studio Server）的开源客户端应用。本应用**不运营集中式云端用户数据库**，不会向开发者自有服务器上传您的个人身份信息、项目数据、会话记录或设备标识；您所连接的所有工作台地址均由您主动扫描配对二维码或手动输入。

在应用商店版本（Android `store` 渠道与 iOS App Store 版本）中，首次启动前本应用不会发起任何网络请求、不会启动后台同步任务，也不会读取任何设备标识符；只有在您明确点击「同意并继续」后，本应用才开始运行。

### 2. 我们收集与处理的信息清单

| 信息类型 | 收集方式与存储位置 | 使用目的 | 是否上传至开发者服务器 |
| --- | --- | --- | --- |
| 自托管服务器地址与昵称 | 用户主动输入或扫描配对二维码，仅保存在本机应用沙盒（Android `SharedPreferences` / iOS `UserDefaults`） | 连接您指定的 ARK Studio 服务端 | 否 |
| 移动端设备访问令牌（`mobile_token`）与服务端公钥（P-256） | 通过您自托管服务端的 `/api/mobile/pair/claim` 或 `/api/mobile/login` 签发，加密存储于本机（Android `EncryptedSharedPreferences` / iOS `Keychain`） | 保持登录态、校验 Cloudflare Tunnel 重连时的服务端身份签名 | 否（仅发送至您配置的自托管服务端） |
| 用户主动提交的文本、审阅意见、图片/附件与会话消息 | 用户在工作台界面主动输入或选取 | 同步至您指定的自托管 ARK Studio 服务端 | 否（仅发送至您配置的自托管服务端） |
| 匿名安装标识（Store 版为随机 UUID） | 仅在同意隐私政策后在应用沙盒内生成随机 UUID（**不采集** `ANDROID_ID`、IMEI、OAID、MAC 地址或 IDFA） | 向您的自托管服务端区分多台已配对设备，便于您在网页端单独吊销某一设备 | 否（仅发送至您配置的自托管服务端） |
| 本地界面偏好与离线缓存 | 本机应用沙盒 | 保存主题、语言、工作台只读缓存以提升加载速度 | 否 |

> **登录密码声明**：使用账号密码登录时，密码仅通过 HTTPS/LAN 直接提交至您自托管服务端的 `/api/mobile/login` 换取设备令牌，客户端**绝不在本地保存明文或加密密码**。

### 3. 系统权限申请与使用说明

| 权限（Android / iOS） | 使用场景 | 是否必需 | 拒绝后的影响 |
| --- | --- | --- | --- |
| 相机（`CAMERA` / `NSCameraUsageDescription`） | 仅在您点击「扫码配对」时实时识别自托管服务端生成的配对/重连二维码；不保存、不上传任何相机画面 | 否（按需申请） | 可改用手动输入服务器地址与账号密码登录 |
| 通知（`POST_NOTIFICATIONS` / `UNUserNotificationCenter`） | 接收您自托管工作台的待审阅、审批与提及提醒 | 否（按需申请） | 不影响应用内正常使用与刷新 |
| 网络与网络状态（`INTERNET`、`ACCESS_NETWORK_STATE`） | 连接您指定的自托管 ARK Studio 服务端 | 是（同意隐私政策后使用） | 无法与自托管服务端通信 |
| 照片/文件选择（系统选择器，无需全局存储权限） | 仅在您主动向助手或评论区上传附件时读取您选中的单个文件 | 否（按需触发） | 不影响浏览与文本交互 |

*注：应用商店版本（Android `store` 渠道）已彻底移除 `REQUEST_INSTALL_PACKAGES` 及应用内 APK 自更新模块，所有版本更新均通过对应应用商店渠道完成。*

### 4. 第三方 SDK 与数据共享清单
- **第三方广告、统计、归因或推送 SDK**：**无（0 个）**。本应用不集成任何广告 SDK、行为统计埋点 SDK、崩溃上报 SDK 或第三方商业推送 SDK。
- **数据共享与转让**：开发者不会向任何第三方出售、出租或共享您的个人信息。若您通过 Cloudflare Quick Tunnel 或其他反向代理连接您的自托管服务端，网络传输受对应通道服务商的隐私条款约束。

### 5. 您的权利：查询、撤回同意与一键清除
依据《中华人民共和国个人信息保护法》（PIPL）及相关法规，您享有以下权利：
1. **撤回同意与清除全部本地数据**：您可随时在应用内「设置 → 关于与合规（About & Legal）」点击「清除本地数据并撤回同意」，应用将立即删除所有已保存服务器、加密令牌、WebView Cookie、离线缓存及随机安装标识，并恢复至未同意状态。
2. **吊销设备令牌**：您可随时在自托管 ARK Studio 网页端的「设置 → 移动设备」中吊销任意已配对手机的访问令牌。
3. **开源代码可审计**：本客户端遵循 AGPL-3.0-only 协议开源，您可完整审计全部网络请求与数据流向。

### 6. 未成年人保护与政策更新
本应用面向具备完全民事行为能力的科研与软件工程从业人员，不主动面向 14 周岁以下未成年人提供服务。若本政策发生重大变更，我们将在应用内通过更新后的隐私政策弹窗重新征得您的明示同意。

---

## Part 2: Privacy Policy (English)

### 1. Overview & Self-Hosted Architecture
ARK Studio is an open-source mobile client designed exclusively to connect to **user-operated, self-hosted** ARK Studio servers. The developer **does not operate a central user database**, does not collect telemetry, and does not receive your account credentials, project content, messages, or device identifiers. All server endpoints are explicitly entered or scanned by you.

In App Store / Google Play builds (`store` flavor on Android and the iOS App Store build), no network connections, background jobs, or identifier lookups occur prior to your explicit acceptance of this Privacy Policy and the Terms of Service.

### 2. Data Handled by the App
- **Server URLs & Display Names**: Entered or scanned by you; stored locally on your device only.
- **Device Access Token (`mobile_token`) & Server P-256 Public Key**: Issued by your self-hosted server via `/api/mobile/pair/claim` or `/api/mobile/login`; stored in platform secure storage (Android Keystore-backed encrypted preferences / Apple Keychain). Passwords are never stored on the device.
- **User Content (Tasks, Reviews, Messages, Uploaded Attachments)**: Transmitted solely between your device and the self-hosted server you configure.
- **Anonymous Installation ID**: In store builds, a random app-scoped UUID generated locally after consent (never reads `ANDROID_ID`, IMEI, OAID, MAC address, or IDFA) so your self-hosted server can identify and revoke individual paired devices.
- **Local Preferences & Read Cache**: Theme, language, and offline feed/node caches stored solely inside the app sandbox.

### 3. Permissions
- **Camera**: Requested on demand only when scanning a pairing or re-link QR code. Camera frames are processed on-device and never recorded or transmitted.
- **Notifications**: Optional; used to alert you of review items and replies from your self-hosted server.
- **Network Access**: Used exclusively to communicate with the self-hosted server(s) you add.

### 4. Third-Party SDKs, Tracking & Data Sharing
- **Zero third-party analytics, advertising, or tracking SDKs.**
- **No tracking (`NSPrivacyTracking = false`)**: We do not track you across apps or websites and do not link data with third-party data brokers.

### 5. Apple App Privacy & Google Play Data Safety Reference
- **Data Used to Track You**: None.
- **Data Collected by Developer**: None (all user content and credentials are transmitted solely to the user's own self-hosted server).
- **Apple Required Reason APIs (`PrivacyInfo.xcprivacy`)**: `NSPrivacyAccessedAPICategoryUserDefaults` (`CA92.1` — app-local preferences only).
- **Encryption in Transit**: Supported via HTTPS/TLS; local LAN `http://` connections are permitted only when explicitly configured by the user for private LAN servers.

### 6. Data Deletion & Consent Withdrawal
You can erase all locally stored tokens, cookies, caches, server entries, and reset your consent status at any time in **Settings → About & Legal → Clear Local Data & Withdraw Consent**, or revoke device tokens from your self-hosted ARK Studio web console. For privacy inquiries, contact `[FILL_PRIVACY_CONTACT_EMAIL]`.
