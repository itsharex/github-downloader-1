# GitTrove Android 界面原型

[Android 适配方案](../../2026-12-26-android-adaptation.md) ｜ [桌面端设计稿](../README.md)

本版采用液态玻璃风格，将设置入口与底部导航分开。共 16 组 Stitch 手机稿，浅色商城首页为 455 × 884 px，其余截图为 393 × 884 px。点击缩略图查看原图，点击 HTML 查看对应源码。

[应用商城](#应用商城) / [搜索](#搜索) / [应用详情与选包](#应用详情与选包) / [我的应用](#我的应用) / [下载管理](#下载管理) / [设置](#设置) / [通用状态](#通用状态)

## 应用商城

| 商城首页，浅色 | 商城首页，深色 |
| :---: | :---: |
| [<img src="app-store/home-light.png" alt="商城首页，浅色" width="208">](app-store/home-light.png)<br>[HTML](app-store/home-light.html)　`_15` | [<img src="app-store/home-dark.png" alt="商城首页，深色" width="180">](app-store/home-dark.png)<br>[HTML](app-store/home-dark.html)　`_2` |

## 搜索

| 搜索首页与最近搜索 | 商城搜索结果 | GitHub 联网搜索中 |
| :---: | :---: | :---: |
| [<img src="search/initial-light.png" alt="搜索首页与最近搜索" width="180">](search/initial-light.png)<br>[HTML](search/initial-light.html)　`_8` | [<img src="search/local-results-light.png" alt="商城搜索结果" width="180">](search/local-results-light.png)<br>[HTML](search/local-results-light.html)　`_4` | [<img src="search/github-loading-light.png" alt="GitHub 联网搜索中" width="180">](search/github-loading-light.png)<br>[HTML](search/github-loading-light.html)　`github` |

## 应用详情与选包

| 应用详情 | 历史版本 | 选择安装包 |
| :---: | :---: | :---: |
| [<img src="app-detail/overview-light.png" alt="应用详情" width="180">](app-detail/overview-light.png)<br>[HTML](app-detail/overview-light.html)　`_5` | [<img src="app-detail/version-history-light.png" alt="历史版本" width="180">](app-detail/version-history-light.png)<br>[HTML](app-detail/version-history-light.html)　`_9` | [<img src="app-detail/apk-selector-light.png" alt="选择安装包" width="180">](app-detail/apk-selector-light.png)<br>[HTML](app-detail/apk-selector-light.html)　`_6` |

## 我的应用

| 应用列表与更新状态 | 暂无关注应用 |
| :---: | :---: |
| [<img src="my-apps/list-light.png" alt="应用列表与更新状态" width="180">](my-apps/list-light.png)<br>[HTML](my-apps/list-light.html)　`_10` | [<img src="my-apps/empty-light.png" alt="暂无关注应用" width="180">](my-apps/empty-light.png)<br>[HTML](my-apps/empty-light.html)　`_11` |

## 下载管理

| 下载任务列表 | 暂无进行中的下载 |
| :---: | :---: |
| [<img src="downloads/manager-light.png" alt="下载任务列表" width="180">](downloads/manager-light.png)<br>[HTML](downloads/manager-light.html)　`_12` | [<img src="downloads/empty-light.png" alt="暂无进行中的下载" width="180">](downloads/empty-light.png)<br>[HTML](downloads/empty-light.html)　`_13` |

| 任务详情，下载中 | 任务详情，校验通过 |
| :---: | :---: |
| [<img src="downloads/task-detail-light.png" alt="任务详情，下载中" width="180">](downloads/task-detail-light.png)<br>[HTML](downloads/task-detail-light.html)　`_7` | [<img src="downloads/task-completed-light.png" alt="任务详情，校验通过" width="180">](downloads/task-completed-light.png)<br>[HTML](downloads/task-completed-light.html)　`_3` |

## 设置

| 应用设置 |
| :---: |
| [<img src="settings/general-light.png" alt="应用设置" width="180">](settings/general-light.png)<br>[HTML](settings/general-light.html)　`_14` |

本次导出未包含「下载通道与镜像」和「安装未知来源应用权限」的目标页，原型中保留入口外观并禁用跳转。

## 通用状态

| 无结果、网络异常与无适用 APK |
| :---: |
| [<img src="states/search-and-availability-light.png" alt="无结果、网络异常与无适用 APK" width="180">](states/search-and-availability-light.png)<br>[HTML](states/search-and-availability-light.html)　`_1` |

截图展示无搜索结果。打开 HTML 可切换到网络异常或无适用 APK 的状态。

## 原稿与预览

- 来源为 `stitch_gittrove_android`。各页标注原导出目录名，截图和 HTML 按功能与状态成对命名。详情页另含[本地配图](app-detail/images/image_1.png)。
- 本地页面链接已按归档路径调整，保留来源参数和返回路径。浏览器预览依赖 Tailwind CDN、Google Fonts 和 jsDelivr，离线查看时请以 PNG 为准。
