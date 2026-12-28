# GitTrove Android 界面原型

[页面交互规范](gittrove.md) ｜ [Android 适配方案](../../2026-12-26-android-adaptation.md) ｜ [桌面端设计稿](../README.md)

这批 Stitch 原型共 35 组。点击缩略图查看原图，点击 HTML 查看对应页面。浅色商城首页为 455 × 884 px，其余截图为 393 × 884 px。

新版底部胶囊从左到右为「应用商城」「搜索」「我的应用」「下载」，「设置」保留独立圆钮。随包交互规范仍以 16 页和左侧三个入口为基准。导航布局请对照本批截图，原生实现约束见 [Android 适配方案](../../2026-12-26-android-adaptation.md)。

[应用商城](#应用商城) / [搜索](#搜索) / [应用详情与选包](#应用详情与选包) / [我的应用](#我的应用) / [下载管理](#下载管理) / [设置](#设置) / [通用状态](#通用状态)

## 应用商城

| 商城首页，浅色 | 商城首页，深色 |
| :---: | :---: |
| [<img src="app-store/home-light.png" alt="商城首页，浅色" width="208">](app-store/home-light.png)<br>[HTML](app-store/home-light.html)　`_1` | [<img src="app-store/home-dark.png" alt="商城首页，深色" width="180">](app-store/home-dark.png)<br>[HTML](app-store/home-dark.html)　`_16` |

| 全部分类，浅色 | 全部分类，深色 |
| :---: | :---: |
| [<img src="app-store/categories-light.png" alt="全部分类，浅色" width="180">](app-store/categories-light.png)<br>[HTML](app-store/categories-light.html)　`_7` | [<img src="app-store/categories-dark.png" alt="全部分类，深色" width="180">](app-store/categories-dark.png)<br>[HTML](app-store/categories-dark.html)　`_8` |

## 搜索

| 搜索首页，浅色 | 搜索首页，深色 | 输入焦点与键盘 |
| :---: | :---: | :---: |
| [<img src="search/home-light.png" alt="搜索首页，浅色" width="180">](search/home-light.png)<br>[HTML](search/home-light.html)　`_9` | [<img src="search/home-dark.png" alt="搜索首页，深色" width="180">](search/home-dark.png)<br>[HTML](search/home-dark.html)　`_18` | [<img src="search/focused-light.png" alt="输入焦点与键盘" width="180">](search/focused-light.png)<br>[HTML](search/focused-light.html)　`_13` |

| 按分类浏览 | 本地匹配与联网入口 | 未找到相关应用 |
| :---: | :---: | :---: |
| [<img src="search/category-results-light.png" alt="按分类浏览" width="180">](search/category-results-light.png)<br>[HTML](search/category-results-light.html)　`_31` | [<img src="search/local-matches-light.png" alt="本地匹配与联网入口" width="180">](search/local-matches-light.png)<br>[HTML](search/local-matches-light.html)　`_17` | [<img src="search/empty-light.png" alt="未找到相关应用" width="180">](search/empty-light.png)<br>[HTML](search/empty-light.html)　`_28` |

| 等待 GitHub 返回结果 | 本地与 GitHub 结果 |
| :---: | :---: |
| [<img src="search/github-waiting-light.png" alt="等待 GitHub 返回结果" width="180">](search/github-waiting-light.png)<br>[HTML](search/github-waiting-light.html)　`github_2` | [<img src="search/github-results-light.png" alt="本地与 GitHub 结果" width="180">](search/github-results-light.png)<br>[HTML](search/github-results-light.html)　`github_3` |

以下三页展示从应用搜索框进入的流程，包含商城结果和 GitHub 检索期间已返回的部分结果。

| 应用搜索与最近记录 | 商城搜索结果 | GitHub 检索与部分结果 |
| :---: | :---: | :---: |
| [<img src="search/initial-light.png" alt="应用搜索与最近记录" width="180">](search/initial-light.png)<br>[HTML](search/initial-light.html)　`_3` | [<img src="search/local-results-light.png" alt="商城搜索结果" width="180">](search/local-results-light.png)<br>[HTML](search/local-results-light.html)　`_11` | [<img src="search/github-loading-light.png" alt="GitHub 检索与部分结果" width="180">](search/github-loading-light.png)<br>[HTML](search/github-loading-light.html)　`github_1` |

## 应用详情与选包

| 软件介绍，英文原文 | 软件介绍，深色原文 | 软件介绍，官方中文文档 |
| :---: | :---: | :---: |
| [<img src="app-detail/overview-light.png" alt="软件介绍，英文原文" width="180">](app-detail/overview-light.png)<br>[HTML](app-detail/overview-light.html)　`_15` | [<img src="app-detail/overview-dark.png" alt="软件介绍，深色原文" width="180">](app-detail/overview-dark.png)<br>[HTML](app-detail/overview-dark.html)　`_32` | [<img src="app-detail/overview-official-zh-light.png" alt="软件介绍，官方中文文档" width="180">](app-detail/overview-official-zh-light.png)<br>[HTML](app-detail/overview-official-zh-light.html)　`_22` |

| 选择翻译服务商 | 正在翻译 |
| :---: | :---: |
| [<img src="app-detail/translation-provider-light.png" alt="选择翻译服务商" width="180">](app-detail/translation-provider-light.png)<br>[HTML](app-detail/translation-provider-light.html)　`_23` | [<img src="app-detail/translating-light.png" alt="正在翻译" width="180">](app-detail/translating-light.png)<br>[HTML](app-detail/translating-light.html)　`_24` |

| 软件介绍，中文译文 | 翻译超时与重试 |
| :---: | :---: |
| [<img src="app-detail/overview-translated-light.png" alt="软件介绍，中文译文" width="180">](app-detail/overview-translated-light.png)<br>[HTML](app-detail/overview-translated-light.html)　`_25` | [<img src="app-detail/translation-timeout-light.png" alt="翻译超时与重试" width="180">](app-detail/translation-timeout-light.png)<br>[HTML](app-detail/translation-timeout-light.html)　`_29` |

| 更新日志，英文原文 | 更新日志，中文译文 | 更新日志，深色译文 |
| :---: | :---: | :---: |
| [<img src="app-detail/changelog-light.png" alt="更新日志，英文原文" width="180">](app-detail/changelog-light.png)<br>[HTML](app-detail/changelog-light.html)　`_26` | [<img src="app-detail/changelog-translated-light.png" alt="更新日志，中文译文" width="180">](app-detail/changelog-translated-light.png)<br>[HTML](app-detail/changelog-translated-light.html)　`_27` | [<img src="app-detail/changelog-translated-dark.png" alt="更新日志，深色译文" width="180">](app-detail/changelog-translated-dark.png)<br>[HTML](app-detail/changelog-translated-dark.html)　`_30` |

| 历史版本 | 选择安装包 |
| :---: | :---: |
| [<img src="app-detail/version-history-light.png" alt="历史版本" width="180">](app-detail/version-history-light.png)<br>[HTML](app-detail/version-history-light.html)　`_4` | [<img src="app-detail/apk-selector-light.png" alt="选择安装包" width="180">](app-detail/apk-selector-light.png)<br>[HTML](app-detail/apk-selector-light.html)　`_20` |

## 我的应用

| 应用列表与更新状态 | 暂无关注应用 |
| :---: | :---: |
| [<img src="my-apps/list-light.png" alt="应用列表与更新状态" width="180">](my-apps/list-light.png)<br>[HTML](my-apps/list-light.html)　`_2` | [<img src="my-apps/empty-light.png" alt="暂无关注应用" width="180">](my-apps/empty-light.png)<br>[HTML](my-apps/empty-light.html)　`_5` |

## 下载管理

| 下载任务列表 | 暂无进行中的下载 |
| :---: | :---: |
| [<img src="downloads/manager-light.png" alt="下载任务列表" width="180">](downloads/manager-light.png)<br>[HTML](downloads/manager-light.html)　`_10` | [<img src="downloads/empty-light.png" alt="暂无进行中的下载" width="180">](downloads/empty-light.png)<br>[HTML](downloads/empty-light.html)　`_14` |

| 任务详情，下载中 | 任务详情，校验通过 |
| :---: | :---: |
| [<img src="downloads/task-detail-light.png" alt="任务详情，下载中" width="180">](downloads/task-detail-light.png)<br>[HTML](downloads/task-detail-light.html)　`_6` | [<img src="downloads/task-completed-light.png" alt="任务详情，校验通过" width="180">](downloads/task-completed-light.png)<br>[HTML](downloads/task-completed-light.html)　`_12` |

## 设置

| 应用设置 |
| :---: |
| [<img src="settings/general-light.png" alt="应用设置" width="180">](settings/general-light.png)<br>[HTML](settings/general-light.html)　`_19` |

导出包未提供「下载通道与镜像」和「安装未知来源应用权限」的目标页，HTML 保留两个入口的外观并禁用跳转。

## 通用状态

| 无结果、网络异常与无适用 APK |
| :---: |
| [<img src="states/search-and-availability-light.png" alt="无结果、网络异常与无适用 APK" width="180">](states/search-and-availability-light.png)<br>[HTML](states/search-and-availability-light.html)　`_21` |

截图展示无搜索结果。打开 HTML 可切换到网络异常或无适用 APK 的状态。

## 原稿与预览

- 来源为 `stitch_gittrove_android (1)`。每页标注原导出目录名，截图与 HTML 按功能和状态成对命名。交互规范保留原文。
- 本地跳转已按归档路径调整，保留来源参数和分类锚点。七份软件介绍原型共用[第一张截图](app-detail/images/overview.png)和[第二张截图](app-detail/images/image_1.png)。
- HTML 预览依赖 Tailwind CDN、Google Fonts 和 jsDelivr。离线查看请使用 PNG。
