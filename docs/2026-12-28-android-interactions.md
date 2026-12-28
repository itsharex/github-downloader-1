# Android 返回手势、输入与按压反馈回归

2026-12-28，`feature/android-adaptation` 快进至 `2341ea4` 后的本地修改。对照[适配方案](2026-12-26-android-adaptation.md)，本轮覆盖 Android 16 官方模拟器上的交互和部分异常路径。未作发布验收。

## 环境和证据

- 两台 Android Emulator，AOSP API 36、arm64-v8a。日常 AVD `GitTrove_API_36` 从 523 覆盖升级，临时 AVD `GitTrove_Isolated_562` 用于断网、通知拒绝和文件变更。通过 ADB 操作系统边缘手势与 LatinIME，使用 `screenrecord` 和 `screencap` 留证。日常 AVD 已恢复原导航模式、硬键盘下软键盘显示设置及安装来源权限，保留复审后的调试包。临时 AVD 已删除。
- 本机证据目录 `build/android-adb-2341ea4/`，未纳入版本控制。使用目录修订 50 的内置快照和 `CHECK_MYGO_PATCHES=1` 构建。首轮验收包 `result/android/github-downloader-0.6.0.apk`，应用 ID `com.lifei6671.githubdownloader.dev`，版本 0.6.0（562）。两个设备读回的 APK 与构建产物 SHA-256 均为 `6dab76dd1202dcdf09b8207fa5ea8aadea592656aa19345c71ad1bb6048b2f1f`，见 `package.log`、`signature.log`。中间包沿用相同构建号，需按下表区分。

## 提交前复审

复审包 `reviewed/android/github-downloader-0.6.0.apk` 沿用 562，SHA-256 为 `48d905ba616ab7da52a2cc655e766887310578075f4a4ac606959a05ec5fb56f`。在日常 AVD 上覆盖安装并读回核对，见 `review-package.log`、`review-signature.log`。本次复测聚焦以下变更，后文 126 个采样点来自复审前的构建。

- 按住安装权限弹窗外的任务行，用系统返回键关闭弹窗，再松手。首轮验收包误开任务详情，见 `reviewBefore.png`、`review-dialog-before.log`。修复后原触摸被消耗，保持在下载列表，重新点击可正常进入详情。侧滑取消保留弹窗，完成侧滑或单点遮罩仅关闭弹窗。见 `reviewRelease.mp4`、`reviewPredictive.mp4`。
- 鼠标点击不再启动触摸反馈计时器。首次运行完整 MyGo UI 测试时 `TestRouterBeforeNavigateAllSources` 报告遗留计时器，见 `review-patched-ui.log`。修复后同一套测试通过，顶层 3451 项通过、7 项跳过，见 `review-ui-final.log`。将该路由测试和弹窗触摸回归纳入 Android 构建检查。
- 新增文件移走后发布恢复的回归断言，核对原 URI 保留、任务待核实、无替代目标。下载器、移动传输和桌面入口测试、相关竞态测试以及主机和 Android arm64 的 vet 通过。见 `review-go.log`、`review-build.log`。

## 首轮复现与修复

| 场景 | 发现 | 修复后的检查 |
| --- | --- | --- |
| 预测性返回 | 恢复上一页的 SurfaceView 遮挡当前页，见 `back.mp4` | 预览期间保留当前表面在前，取消时复位。首轮验收包 `resultBack.mp4` 左侧拖入再退回，账号页和输入保持。右侧完成返回只退到原设置位置。中间包 `dark.mp4`、`layers.mp4` 覆盖深色、语言菜单等 |
| 安装权限弹窗 | 手指刚触及遮罩就关闭弹窗，取消手势也会误退。见 `denyback.mp4`、`dialogFinal.mp4` | 遮罩等抬手才处理，跳过无输入层。首轮验收包 `resultDialog.mp4` 取消仍停留，完成仅关弹窗。中间包另测点击遮罩关闭、系统安装器取消保留文件，见 `tapD.png`、`installCancelled.png` |
| 系统软键盘 | 组词期间本地结果和按钮迟至失焦才更新，见 `ime.mp4`、`sourceInput.png`、`accountType.png` | 按字段设置键盘类型，关闭自动纠正与自动大写。首轮验收包 `resultIME.mp4` 逐键输入 linker，得到本地结果，返回先收键盘，重触重开，系统搜索键提交并收起，见 `remoteResult.png`。软件源预览、公开 Star 按钮输入即启用，错误提示避开底栏。横竖屏代理密码保持遮蔽，焦点在键盘上方，见 `passPortrait.png`、`passLandRetap.png` |
| 快点反馈 | 快点时父控件已有反馈，组内文字或图标可能无反馈，见 `group-before.log` | 组内复用 84 ms 按压反馈，结束按实际触摸状态还原。构建测试覆盖快点、滚动取消、遮罩取消、重开键盘和输入框避让 |
| 文件移动或改名 | 移动后原 URI 仍可查，误报权限不明，见 `missingAction.png`、`transfer.log` | 核实归属、卷、URI 及公开状态后识别位置变化，不向移动后的路径授予访问。首轮验收包 `movedAction.png`、`renamedAction.png`、`deletedAction.png` 均提供重新下载。原名和内容恢复后核验成功，见 `restoredPath.png`。权限、归属或名称不明仍阻止使用，发布恢复不将移动视作可重建的丢失行 |

## 控件采样和异常路径

`buttons.tsv` 每行记录页面、控件、按住时相对原图变化的颜色通道数、取消后相对原图的变化数。1080 × 2400 竖屏，ADB 注入 DOWN 后等待 230 ms，CANCEL 后等待 240 ms。取触点附近 150 × 112 像素区域，单通道差值大于 14 计入。各页 `*-samples.png` 从左到右为原图、按住、取消后。

- 共 126 个采样点，122 个可用控件按住有变化，4 个禁用控件无变化，取消后所有采样区域变化数为零。前 100 点来自修复按压反馈后的中间包，首轮验收包另测 26 点，覆盖远端及本地结果、重新下载、管理应用与分类、公开 Star 导入、软件源预览。采样不能证明每帧时长、所有动态按钮或点击后的业务结果。
- 中间包覆盖空列表、空输入、非法链接、无 Release、通知拒绝、断网搜索和重试、等待与暂停后恢复、内容损坏。隔离机实际下载 Linker v0.7.21，GitHub 302 至 release-assets.githubusercontent.com 200，29,999,533 字节，SHA-256 与商城快照匹配。见 `queue.mp4`、`transfer.log`、`tamper.png`。本次传输从偏移 0 开始，未据此认定非零偏移续传通过。
- 首轮验收包补测非法账号和软件源、离线导入及重试、离线预览、文件删除后断网重新排队并确认取消，原成功历史保留。见 `userError.png`、`srcInvalid.png`、`starsRetry.png`、`sourceOffline.png`、`resumeQueued.png`、`afterConfirmList.png`。
- Android 测试二进制在模拟器运行 [62 个错误反馈断言](../cmd/desktop/feedback_android_test.go)，含 25 种请求错误的中英文映射和 12 个任务场景。错误由测试构造。九个相关 Go 包通过，`branches.log` 保留 7 项跳过，涉及在线目录、公开检索下载、真实中转续传与独立子进程入口。最后修改后重跑下载器及桌面入口测试、定向竞态检查、主机和 Android arm64 的 vet，均通过。补丁 UI 测试、调试 APK/AAB 构建和 APK 签名校验通过。
- 未实测真机、其他输入法、厂商手势、真实登录授权、全部外部源与第三方服务。本构建未配置 GitHub 登录。未全量复跑[阶段放行项](2026-12-26-android-adaptation.md#51-顺序交付和放行条件)。
