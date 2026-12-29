# Stitch 界面索引

[Android 手机原型](android/README.md)单独收录 35 组液态玻璃风格截图和 HTML 源码，附[页面交互规范](android/gittrove.md)。以下为桌面端设计稿。

**这里的 PNG 是桌面端视觉验收基准。** 按[设计基准](../../DESIGN.md)选择对应稿件，先看 PNG，再查同名 HTML。截图与 HTML 有出入时以 PNG 的可见结果为准。Windows 和 macOS 的标题栏分别看下方平台稿，导航顺序以[当前规范](../2026-12-13-ui-design.md)为准。顶部胶囊默认六项，「我的应用」在首位，「应用商城」在第二位，关闭软件推荐后隐藏商城。

共 44 组桌面 Stitch 稿，含 25 组原稿、5 组[应用详情](#app-detail)、3 组[更新日志](#release-notes)、4 组[发行附件](#release-assets)、4 组[自动下载](#auto-download)和 3 组[应用商城](#app-store)补充稿。每组 HTML 和 PNG 在同一目录下，只有扩展名不同。点击截图查看原图，点击 HTML 查看对应源码。表中「—」表示本次未提供该主题。GitHub 账号与收藏的 MyGo 离屏截图单独列出，不计入配对数。

浏览器预览可能依赖 Tailwind CDN 与 Google Fonts。MyGo 不加载这些在线资源。原生适配按 [UI 设计规范](../2026-12-13-ui-design.md) 执行，[Stitch 设计说明](github_accelerator_glassmorphism_design_system.md)用于查阅视觉变量。功能范围和实际取数见[产品需求](../2026-12-11-product-requirements.md)和[数据盘点](../2026-12-12-ui-data-inventory.md)。

## 主界面

| 页面与状态 | 浅色 | 深色 |
| --- | --- | --- |
| 连接概览（历史稿） | [![连接概览，浅色](overview/light.png)](overview/light.png)<br>[HTML](overview/light.html)　[原图](overview/light.png) | [![连接概览，深色](overview/dark.png)](overview/dark.png)<br>[HTML](overview/dark.html)　[原图](overview/dark.png) |
| 版本查询 | [![版本查询，浅色](release-query/light.png)](release-query/light.png)<br>[HTML](release-query/light.html)　[原图](release-query/light.png) | [![版本查询，深色](release-query/dark.png)](release-query/dark.png)<br>[HTML](release-query/dark.html)　[原图](release-query/dark.png) |
| 下载任务 | [![下载任务，浅色](downloads/light.png)](downloads/light.png)<br>[HTML](downloads/light.html)　[原图](downloads/light.png) | [![下载任务，深色](downloads/dark.png)](downloads/dark.png)<br>[HTML](downloads/dark.html)　[原图](downloads/dark.png) |
| 我的应用 / 卡片网格 | [![我的应用 / 卡片网格，浅色](my-apps/grid-light.png)](my-apps/grid-light.png)<br>[HTML](my-apps/grid-light.html)　[原图](my-apps/grid-light.png) | [![我的应用 / 卡片网格，深色](my-apps/grid-dark.png)](my-apps/grid-dark.png)<br>[HTML](my-apps/grid-dark.html)　[原图](my-apps/grid-dark.png) |
| 网络诊断 / 高级详情收起 | [![网络诊断 / 高级详情收起，浅色](diagnostics/collapsed-light.png)](diagnostics/collapsed-light.png)<br>[HTML](diagnostics/collapsed-light.html)　[原图](diagnostics/collapsed-light.png) | [![网络诊断 / 高级详情收起，深色](diagnostics/collapsed-dark.png)](diagnostics/collapsed-dark.png)<br>[HTML](diagnostics/collapsed-dark.html)　[原图](diagnostics/collapsed-dark.png) |
| 网络诊断 / 高级详情展开 | [![网络诊断 / 高级详情展开，浅色](diagnostics/expanded-light.png)](diagnostics/expanded-light.png)<br>[HTML](diagnostics/expanded-light.html)　[原图](diagnostics/expanded-light.png) | [![网络诊断 / 高级详情展开，深色](diagnostics/expanded-dark.png)](diagnostics/expanded-dark.png)<br>[HTML](diagnostics/expanded-dark.html)　[原图](diagnostics/expanded-dark.png) |

<a id="app-detail"></a>

## 我的应用与应用商城共用详情

2026-12-26 更新。两个入口共用「详情」「更新日志」「发行附件」共 12 组设计稿。下表为「详情」页签的 5 组。PNG 展示「我的应用」的完整页签。**应用商城只去掉「自动下载」**，保留「详情」「更新日志」「发行附件」，不为缺少的页签留空。软件介绍和版本下载区都在「详情」内。

| 窗口或状态 | 原图 | 设计要点 | 我的应用 | 应用商城 |
| --- | --- | --- | --- | --- |
| 宽窗口，浅色 | [<img src="app-detail/light.png" alt="宽窗口，浅色" width="220">](app-detail/light.png) | README 原文，右侧显示版本与下载 | [HTML](app-detail/light.html) | [HTML](app-detail/light.html?app-store) |
| 宽窗口，深色 | [<img src="app-detail/dark.png" alt="宽窗口，深色" width="220">](app-detail/dark.png) | README 原文，右侧显示版本与下载 | [HTML](app-detail/dark.html) | [HTML](app-detail/dark.html?app-store) |
| 窄窗口，浅色 | [<img src="app-detail/narrow-light.png" alt="窄窗口，浅色" width="220">](app-detail/narrow-light.png) | 标题操作换行，版本与下载移到 README 上方 | [HTML](app-detail/narrow-light.html) | [HTML](app-detail/narrow-light.html?app-store) |
| 中文译文，浅色 | [<img src="app-detail/readme-translated-light.png" alt="中文译文，浅色" width="220">](app-detail/readme-translated-light.png) | 切换原文与中文译文 | [HTML](app-detail/readme-translated-light.html) | [HTML](app-detail/readme-translated-light.html?app-store) |
| 异常与重试，浅色 | [<img src="app-detail/readme-error-light.png" alt="异常与重试，浅色" width="220">](app-detail/readme-error-light.png) | 翻译失败时保留原文，图片可单独重试 | [HTML](app-detail/readme-error-light.html) | [HTML](app-detail/readme-error-light.html?app-store) |

三个共用页签均可在 HTML 地址末尾加上 `?app-store` 预览商城。异常稿右上角的预览按钮可切换到 README 加载失败状态，仅用于演示。

<a id="release-notes"></a>

## 更新日志

「我的应用」和「应用商城」共用。浅色原文的 HTML 可预览原文、翻译中、翻译失败、暂无更新日志、加载中和加载失败。状态选择器仅用于设计预览。

| 状态 | 原图 | 设计要点 | 我的应用 | 应用商城 |
| --- | --- | --- | --- | --- |
| 原文，浅色 | [<img src="app-detail/release-notes/light.png" alt="更新日志，原文，浅色" width="220">](app-detail/release-notes/light.png) | 正文、引用、表格和代码块，可切换加载与翻译状态 | [HTML](app-detail/release-notes/light.html) | [HTML](app-detail/release-notes/light.html?app-store) |
| 原文，深色 | [<img src="app-detail/release-notes/dark.png" alt="更新日志，原文，深色" width="220">](app-detail/release-notes/dark.png) | 深色正文、缓存时间和原始发行日志链接 | [HTML](app-detail/release-notes/dark.html) | [HTML](app-detail/release-notes/dark.html?app-store) |
| 译文，浅色 | [<img src="app-detail/release-notes/translated-light.png" alt="更新日志，译文，浅色" width="220">](app-detail/release-notes/translated-light.png) | 翻译完成后切换原文与中文译文 | [HTML](app-detail/release-notes/translated-light.html) | [HTML](app-detail/release-notes/translated-light.html?app-store) |

<a id="release-assets"></a>

## 发行附件

「我的应用」和「应用商城」共用。常规视图按当前设备筛选，全部系统和多选模式分别见下表。

| 状态 | 原图 | 设计要点 | 我的应用 | 应用商城 |
| --- | --- | --- | --- | --- |
| 当前设备，浅色 | [<img src="app-detail/release-assets/light.png" alt="发行附件，当前设备，浅色" width="220">](app-detail/release-assets/light.png) | 按系统与架构筛选，显示推荐下载、进度和任务状态 | [HTML](app-detail/release-assets/light.html) | [HTML](app-detail/release-assets/light.html?app-store) |
| 当前设备，深色 | [<img src="app-detail/release-assets/dark.png" alt="发行附件，当前设备，深色" width="220">](app-detail/release-assets/dark.png) | 深色推荐区、其他发行包和折叠分组 | [HTML](app-detail/release-assets/dark.html) | [HTML](app-detail/release-assets/dark.html?app-store) |
| 全部系统，浅色 | [<img src="app-detail/release-assets/all-platforms-light.png" alt="发行附件，全部系统，浅色" width="220">](app-detail/release-assets/all-platforms-light.png) | 显示所有系统与架构的文件，保留本机推荐 | [HTML](app-detail/release-assets/all-platforms-light.html) | [HTML](app-detail/release-assets/all-platforms-light.html?app-store) |
| 多选，浅色 | [<img src="app-detail/release-assets/multi-select-light.png" alt="发行附件，多选，浅色" width="220">](app-detail/release-assets/multi-select-light.png) | 勾选附件，在底栏汇总已选数量、大小并批量下载 | [HTML](app-detail/release-assets/multi-select-light.html) | [HTML](app-detail/release-assets/multi-select-light.html?app-store) |

<a id="auto-download"></a>

## 我的应用 / 自动下载

仅「我的应用」显示此页签。以下 4 组新稿覆盖已启用、停用草稿和高级设置。规则推导和历史批量下载弹窗未提供新稿，交互见[自动下载规范](../2026-12-13-ui-design.md#2026-12-15-发行版订阅与自动下载)。

| 状态 | 原图 | 设计要点 | 源码 |
| --- | --- | --- | --- |
| 已启用，浅色 | [<img src="my-apps/auto-download/light.png" alt="我的应用 / 自动下载，已启用，浅色" width="220">](my-apps/auto-download/light.png) | 两条规则、下载策略、实时匹配预览与已保存状态 | [HTML](my-apps/auto-download/light.html) |
| 已启用，深色 | [<img src="my-apps/auto-download/dark.png" alt="我的应用 / 自动下载，已启用，深色" width="220">](my-apps/auto-download/dark.png) | 深色规则列表、下载策略和匹配预览 | [HTML](my-apps/auto-download/dark.html) |
| 无规则草稿，浅色 | [<img src="my-apps/auto-download/empty-draft-light.png" alt="我的应用 / 自动下载，无规则草稿，浅色" width="220">](my-apps/auto-download/empty-draft-light.png) | 自动下载停用，展示创建规则入口和空预览 | [HTML](my-apps/auto-download/empty-draft-light.html) |
| 高级设置展开，浅色 | [<img src="my-apps/auto-download/advanced-expanded-light.png" alt="我的应用 / 自动下载，高级设置展开，浅色" width="220">](my-apps/auto-download/advanced-expanded-light.png) | 下载目录、文件组织方式、单版本限额与未保存提示 | [HTML](my-apps/auto-download/advanced-expanded-light.html) |

<a id="app-store"></a>

## 应用商城

2026-12-19 补充稿。商城卡片宽度、侧栏和版本对比以「我的应用」为准。系统、架构分段控件置于搜索框前。点击项目标题、应用图标或详情图标打开详情弹窗，快照、手动刷新和历史版本均使用[共用详情稿](#app-detail)，不显示「自动下载」。批量收录稿仅归档。

| 页面与状态 | 浅色预览 | 源码 |
| --- | --- | --- |
| 商城列表 | [<img src="app-store/grid-light.png" alt="商城列表，浅色" width="240">](app-store/grid-light.png) | [HTML](app-store/grid-light.html) |
| 批量收录（已停用） | [<img src="app-store/batch-light.png" alt="批量收录，浅色" width="240">](app-store/batch-light.png) | [HTML](app-store/batch-light.html) |
| 快捷下载 | [<img src="app-store/quick-download-light.png" alt="快捷下载，浅色" width="240">](app-store/quick-download-light.png) | [HTML](app-store/quick-download-light.html) |

## 应用设置

| 页面与状态 | 浅色 | 深色 |
| --- | --- | --- |
| 常规设置 | [![常规设置，浅色](settings/general-light.png)](settings/general-light.png)<br>[HTML](settings/general-light.html)　[原图](settings/general-light.png) | [![常规设置，深色](settings/general-dark.png)](settings/general-dark.png)<br>[HTML](settings/general-dark.html)　[原图](settings/general-dark.png) |
| 网络优化 | [![网络优化，浅色](settings/network-light.png)](settings/network-light.png)<br>[HTML](settings/network-light.html)　[原图](settings/network-light.png) | [![网络优化，深色](settings/network-dark.png)](settings/network-dark.png)<br>[HTML](settings/network-dark.html)　[原图](settings/network-dark.png) |
| IP 地址库 | [![IP 地址库，浅色](settings/ip-library-light.png)](settings/ip-library-light.png)<br>[HTML](settings/ip-library-light.html)　[原图](settings/ip-library-light.png) | [![IP 地址库，深色](settings/ip-library-dark.png)](settings/ip-library-dark.png)<br>[HTML](settings/ip-library-dark.html)　[原图](settings/ip-library-dark.png) |
| 备用通道 | [![备用通道，浅色](settings/channels-light.png)](settings/channels-light.png)<br>[HTML](settings/channels-light.html)　[原图](settings/channels-light.png) | [![备用通道，深色](settings/channels-dark.png)](settings/channels-dark.png)<br>[HTML](settings/channels-dark.html)　[原图](settings/channels-dark.png) |
| 下载与应用 | [![下载与应用，浅色](settings/downloads-light.png)](settings/downloads-light.png)<br>[HTML](settings/downloads-light.html)　[原图](settings/downloads-light.png) | — |
| 数据与日志 | [![数据与日志，浅色](settings/data-light.png)](settings/data-light.png)<br>[HTML](settings/data-light.html)　[原图](settings/data-light.png) | — |
| 关于软件 | [![关于软件，浅色](settings/about-light.png)](settings/about-light.png)<br>[HTML](settings/about-light.html)　[原图](settings/about-light.png) | — |

## GitHub 账号与收藏

新增状态没有对应的独立 Stitch 稿。以下是沿用设置与我的应用设计的 MyGo 原生离屏基准，数据为测试样本。可通过 [TestLibraryHeaderModes](../../internal/ui/layout_test.go)、[TestStarInlineSource 和 TestAccountAndStarScreens](../../internal/ui/account_test.go) 配合 STITCH_PREVIEW 输出。

| 页面 | 浅色中文 | 深色英文 |
| --- | --- | --- |
| 设置中的 GitHub 账号 | [已连接](github-account/account-light.png) | [小窗口](github-account/account-dark.png) |
| 我的应用导入入口 | [并排按钮](github-account/toolbar-light.png) | [小窗口](github-account/toolbar-dark.png) |
| 行内输入用户名 | [公开收藏](github-account/source-light.png) | [小窗口](github-account/source-dark.png) |
| 行内选择本人收藏 | [已登录](github-account/mine-light.png) | [小窗口](github-account/mine-dark.png) |
| GitHub 登录授权 | [未登录](github-account/account-login-light.png) | [小窗口](github-account/account-login-dark.png) |
| 收藏导入 | [预览](github-account/import-light.png) | [小窗口](github-account/import-dark.png) |
| 收藏筛选 | [筛选图标与 Star 数量](github-account/filters-light.png) | [小窗口](github-account/filters-dark.png) |
| 收藏语言多选 | [编程语言筛选](github-account/languages-light.png) | [小窗口](github-account/languages-dark.png) |
| 收藏导入结果 | [底部通知](github-account/result-light.png) | [小窗口](github-account/result-dark.png) |
| 读取收藏 | [停止按钮](github-account/loading-light.png) | [小窗口](github-account/loading-dark.png) |

## 连接概览的平台标题栏

| macOS 浅色 / 左上角窗口按钮 | Windows 浅色 / 右上角窗口按钮 |
| --- | --- |
| [![macOS 标题栏](overview/macos-light.png)](overview/macos-light.png)<br>[HTML](overview/macos-light.html)　[原图](overview/macos-light.png) | [![Windows 标题栏](overview/windows-light.png)](overview/windows-light.png)<br>[HTML](overview/windows-light.html)　[原图](overview/windows-light.png) |

<details>
<summary>原始文件对照表</summary>

「详情」页签的 5 组原始路径相对于 `stitch_gittrove/`。更新日志、发行附件和自动下载来自 `stitch_gittrove (1)/`，表中保留这次导出的目录名。其余路径相对于 `docs/design/`。原始 HTML 均名为 `code.html`，截图按实际页面、主题、展开状态和窗口按钮归类。

| 现文件名（不含扩展名） | 原 HTML 目录 | 原截图路径 |
| --- | --- | --- |
| `overview/light` | `lagom_1` | `lagom_1/WinShun_20261212_104047.png` |
| `overview/dark` | `lagom_6` | `lagom_2/WinShun_20261212_104120.png` |
| `overview/macos-light` | `macos` | `macos/WinShun_20261212_104612.png` |
| `overview/windows-light` | `windows` | `windows/WinShun_20261212_104622.png` |
| `release-query/light` | `lagom_2` | `lagom_3/WinShun_20261212_104143.png` |
| `release-query/dark` | `lagom_7` | `lagom_4/WinShun_20261212_104211.png` |
| `downloads/light` | `lagom_3` | `lagom_5/WinShun_20261212_104231.png` |
| `downloads/dark` | `lagom_8` | `lagom_6/WinShun_20261212_104242.png` |
| `my-apps/grid-light` | `myappslagom.html` | `lagom_7/WinShun_20261212_104251.png` |
| `my-apps/grid-dark` | `myappslagomdark.html` | `lagom_8/WinShun_20261212_104259.png` |
| `app-detail/light` | `gittrove_4` | `gittrove_4/screen.png` |
| `app-detail/dark` | `gittrove_2` | `gittrove_2/screen.png` |
| `app-detail/narrow-light` | `gittrove_1` | `gittrove_1/screen.png` |
| `app-detail/readme-translated-light` | `gittrove_readme` | `gittrove_readme/screen.png` |
| `app-detail/readme-error-light` | `gittrove_3` | `gittrove_3/screen.png` |
| `app-detail/release-notes/light` | `stitch_gittrove (1)/gittrove_1` | `stitch_gittrove (1)/gittrove_1/screen.png` |
| `app-detail/release-notes/dark` | `stitch_gittrove (1)/gittrove_3` | `stitch_gittrove (1)/gittrove_3/screen.png` |
| `app-detail/release-notes/translated-light` | `stitch_gittrove (1)/gittrove_5` | `stitch_gittrove (1)/gittrove_5/screen.png` |
| `app-detail/release-assets/light` | `stitch_gittrove (1)/gittrove_2` | `stitch_gittrove (1)/gittrove_2/screen.png` |
| `app-detail/release-assets/dark` | `stitch_gittrove (1)/gittrove_4` | `stitch_gittrove (1)/gittrove_4/screen.png` |
| `app-detail/release-assets/all-platforms-light` | `stitch_gittrove (1)/gittrove_10` | `stitch_gittrove (1)/gittrove_10/screen.png` |
| `app-detail/release-assets/multi-select-light` | `stitch_gittrove (1)/gittrove_6` | `stitch_gittrove (1)/gittrove_6/screen.png` |
| `my-apps/auto-download/light` | `stitch_gittrove (1)/gittrove_7` | `stitch_gittrove (1)/gittrove_7/screen.png` |
| `my-apps/auto-download/dark` | `stitch_gittrove (1)/gittrove_8` | `stitch_gittrove (1)/gittrove_8/screen.png` |
| `my-apps/auto-download/empty-draft-light` | `stitch_gittrove (1)/gittrove_9` | `stitch_gittrove (1)/gittrove_9/screen.png` |
| `my-apps/auto-download/advanced-expanded-light` | `stitch_gittrove (1)/gittrove_11` | `stitch_gittrove (1)/gittrove_11/screen.png` |
| `diagnostics/collapsed-light` | `lagom_4` | `lagom_11/WinShun_20261212_104328.png` |
| `diagnostics/collapsed-dark` | `lagom_9` | `lagom_12/WinShun_20261212_104336.png` |
| `diagnostics/expanded-light` | `lagom_10` | `lagom_12/WinShun_20261212_104358.png` |
| `diagnostics/expanded-dark` | `lagom_11` | `lagom_12/WinShun_20261212_104411.png` |
| `settings/general-light` | `lagom_5` | `myappsdetaillagom.html/WinShun_20261212_104424.png` |
| `settings/general-dark` | `lagom_12` | `myappsdetaillagom.html/WinShun_20261212_104431.png` |
| `settings/network-light` | `settingsnetworklagom.html` | `myappslagom.html/WinShun_20261212_104439.png` |
| `settings/network-dark` | `settingsnetworklagomdark.html` | `myappslagomdark.html/WinShun_20261212_104448.png` |
| `settings/ip-library-light` | `settingsiplibrarylagom.html` | `settingsaboutlagom.html/WinShun_20261212_104456.png` |
| `settings/ip-library-dark` | `settingsiplibrarylagomdark.html` | `settingschannelslagomdark.html/WinShun_20261212_104503.png` |
| `settings/channels-light` | `settingschannelslagom.html` | `settingsdatalagom.html/WinShun_20261212_104515.png` |
| `settings/channels-dark` | `settingschannelslagomdark.html` | `settingsiplibrarylagomdark.html/WinShun_20261212_104524.png` |
| `settings/downloads-light` | `settingsdownloadslagom.html` | `settingsiplibrarylagom.html/WinShun_20261212_104533.png` |
| `settings/data-light` | `settingsdatalagom.html` | `settingsnetworklagom.html/WinShun_20261212_104547.png` |
| `settings/about-light` | `settingsaboutlagom.html` | `settingsnetworklagom.html/WinShun_20261212_104556.png` |

</details>
