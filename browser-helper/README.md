# FlatNas 专用助手（云栖阁优化版 3.4）

基于上游 FlatNas 专用助手 3.3 的优化版源码。云栖阁设置页「下载浏览器助手」
提供的 `flatnas-helper.zip` 即由本目录文件打包（另含 `assets/logo.png` 图标，
二进制文件未入库，打包时从旧包取用）。

## 3.4 优化内容（2026-12-16）

上游 3.3 的解除 iframe 限制规则（declarativeNetRequest modifyHeaders）条件只有
`resourceTypes: ["sub_frame"]`，未限定发起方，会对**所有网站**的内嵌框剥掉
CSP / X-Frame-Options / COOP / COEP / CORP 与 Referer。Cloudflare 人机验证框
（challenges.cloudflare.com 的 iframe）被改头后失效，装了插件的浏览器打开需要
Cloudflare 认证的网页时认证框弹不出来。

3.4 修正（`assets/index.js-COlomDHe.js` 规则 condition）：

- `initiatorDomains` 限定为插件里配置的 NAS 地址主机名，解除限制只在云栖阁
  页面内嵌其他网站时生效，其他网站一概不碰；
- `excludedRequestDomains: ["challenges.cloudflare.com"]`，Cloudflare 认证框
  永不改头，人机验证正常弹出。

收藏书签、右键发送、内嵌网页等原有功能不受影响。已在远程电脑实测通过。

## 安装

解压插件包后，在 Chrome 扩展页开启「开发者模式」，点「加载已解压的扩展程序」
选择解压目录；旧版先停用或删除，避免两个版本同时运行。
