# Android M4 后回归记录

2026-12-26，`feature/android-adaptation`，基于 `09b91b9` 及本地工作区。对照[适配方案第 5 节](2026-12-26-android-adaptation.md#5-分阶段实施与验收)，本轮补测安装、恢复、升级和显示。**开发包回归部分通过，尚不具备公开测试放行条件。** 以下均为 ARM64 模拟器，除单列的 507 真机安装外，无新增真机证据。

## 验证对象

- 最终包 `build/android-regression-510/android/github-downloader-0.5.0.apk`，应用 ID `com.lifei6671.githubdownloader.dev`，版本 0.5.0（510），SHA-256 为 `a957514e4d63121d3cb9d1d06bbfaedd738a90c8031f49789857de9aa8415838`。508、509 为中间调试构建。沿用 [M1 构建方法](2026-12-26-android-m1.md#构建与证据)和目录修订 50，快照 ZIP 摘要一致。本地证据在 `build/android-regression-510/`，中间包证据在相邻同前缀目录。
- API 29 AOSP、API 36 AOSP 和 API 36 Google APIs 16 KB 镜像上安装的 510 字节摘要一致。16 KB 专用镜像离线使用。日常模拟器及真机未更新。本轮未使用 Play 商店。
- 先前的 OPPO PLG110（API 37、ARM64）实测 [M4 507](2026-12-26-android-m4.md) 经手机确认安装成功，冷启动 1275 ms，进程与前台 Activity 均已确认。仅作安装和启动记录，510 真机为 `NOT_RUN`。

## 下载、安装和恢复

**正常流程（A10、A15 的模拟器场景）**。API 36 AOSP，4 KB，经模拟器联网，未登录。新装首页搜索 Bettbox，查看介绍、手选 v1.20.6 ARM64，拒绝通知，官方路径下载 49,008,957 字节。根据商城快照校验，未宣称获得官方摘要。用户操作在系统设置授予安装来源权限，返回后再次点击并经系统安装器确认。系统登记下载器为安装来源，`com.appshub.bettbox` 版本 1.20.6（2026122401），回调成功。未运行 Bettbox。下载和已安装文件的 SHA-256 同为 `b0a4ef5bbaa24f2cd70453c7b1acb06c3976278a3fbd432bfc10ff646e104bf3`，重启仍为一条成功历史。见 `market-install.mp4`、`callback.png`、`4k.log`。

系统工具能查到安装版本，应用自身仍显示未知，未扩大包查询权限。应用库当轮还显示限流等待，见 `installedVersion.png`。不计作在线更新检查通过。未采集运营商、逐跳流量、冷暖请求数或稳定性统计，不推断网络性能。

**媒体库冲突（A25–A27、A51、A63 相关场景）**。API 36 AOSP 隔离设备。卸载测试应用后，在模拟器中移除样本文件并保留失去归属的同名媒体行，重装再下载。系统先移动文件，随后解除待发布标记时发生 `SQLiteConstraintException`。原 URI 查询仍为待发布，读取文件描述符却失败。

- 509 复现。点击继续保存后目录出现两份相同 APK。见 `build/android-regression-509/incident.log`、`media.log`、`reinstall.mp4`，对应回归测试在修复前失败，见 `before-fix.log`。
- 510 修复。[发布恢复](../internal/downloader/media.go)在退出已记公开意图的临界区前先核对原 URI 的可读性、长度和摘要。无法核实时保留意图，禁止重写、删除或补记成功。原待发布内容完整时仍允许继续原目标。[测试](../internal/downloader/media_test.go)覆盖改名和公开两处失败，以及完整待发布内容继续保存，见 `regression.log`。
- 510 注入相同冲突后进入待核实。断网重新检查两次、杀进程重开、确认结束核实、再次重启，状态为 `SaveUnknown`，仅一次插入、一次写入、一次公开尝试，成功历史为零，公共目录只有一份文件且摘要未变。未操作无归属的旧媒体行。见 `stale.log`、`review.png`、`afterRestart.png`、`end.png`。此异常仍需用户核对文件。

## 页面与升级

- A14。按[手机稿](design/android/README.md)复核商城、详情和选包。修复深色收藏与分享位图、显式字号未跟随系统、精选卡片挤掉标题和大字横屏无法选包。短窗口整页滚动，正常高度仅滚动附件列表。API 29 英文 150% 选包、API 36 深色中文 200% 横屏滚动至确认再转竖屏，选项保留。见 `en150.png`、`englishPicker.png`、`wideConfirm.png`、`portraitSelected.png`。目录内容保留上游语言。
- 16 KB 设备使用自动 GPU 与 SwiftShader 均见页面切换后左上角黑块。MyGo 原生转场结束后重新计算透明区域。508 的 `swiftHot.png` 保留失败，509 连续六次设置页及分享页复测未见遮挡，510 见 `settings16.png`、`hotShare16.png`。离线分享进入正确的仓库，页面显示载入失败符合断网预期。
- A19、A20、A42、A61。API 36 的 4 KB、16 KB 均冷启动、冷热分享和 SQLite 重开。16 KB 读回 16384，两项兼容属性为 false、true，`pageSizeCompat=0`。505 → 506 → 507 → 508 连续覆盖升级，随后安装 509 及 510，首次安装时间和仅 Wi-Fi 设置保留。中间 509 曾同构建号替换本地试验包，不能作为严格递增的正式候选演练。510 修改设置后冷启动读回正确，数据库快速检查通过。见 `build/android-regression-508/upgrade-final.log`、`16k.log`、`29.log` 和 `4k.log`。

## 工程检查及剩余门禁

`gofmt`、`go test ./...`、`go vet ./...`、`go test -race ./...`、`go build ./...`、Android ARM64 交叉 vet、MyGo Android 与 macOS Universal 构建通过。调试签名、清单、快照及两个 ABI 的 ELF 和 APK 对齐检查通过。见 `signature.log`、`alignment.log` 和 `SHA256SUMS`。未运行远端 CI 或执行发布。

本轮修改在 `cmd/desktop/{main,design,detail,market,library,settings,routes,transfer,versions}_android.go`、`cmd/desktop/android/GitTrovePlugin.kt`、`internal/downloader/media{,_test}.go` 和 `mygo.json`。仍需真机安装与生命周期、后台传输、网络切换及存储恢复验证。TalkBack、实际多窗口、全部视觉状态和真实账号流程未完成。第三方真实服务、外部代理和独立软件源全流程、正式签名及发行演练沿用各阶段保留项。完整 P0 继续受[放行条件](2026-12-26-android-adaptation.md#51-顺序交付和放行条件)约束。
