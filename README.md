# 词典笔 P5 AI 实验室（P5 AI Lab）

[English](README.en.md)

面向有道词典笔 P5 的本地 AI 答疑方案：一个原生 QuickJS/Falcon MiniApp「AI学习助手」（appid `8005262200000001`）与本机 Go 桥接服务。全部历史、用量与配置保存在设备本地，不依赖 WebView 或外部前端框架。

> 本项目是按设备实际 960×266 逻辑屏适配的原生 MiniApp，不是 Android APK。

## 主要功能

- **原生风格排版**：自研 Markdown + LaTeX 解析器（`markdown.js`）与原生布局组件，支持段落换行、标题、粗体/斜体/删除线、列表、引用、代码、行内与独立公式，以及化学方程式（下标、电荷、反应箭头、`\mathrm`、`\ce` 等）；使用系统 `OPPOSans` 字体与按容器宽度折行（`textwrap.js`）。
- **问答与追问**：文字提问、多轮追问、重新生成与版本切换、补充重答、作文专项模式、扫描题追加；流式生成中显示进度，可随时停止并保留已生成内容。
- **全屏查看**：每条回答可切换全宽覆盖层阅读与滚动。
- **答疑记录**：本机 JSON 存储，默认最多保留 500 条，支持搜索、排序、加载更多、单条删除与清空；删除不影响 Token 用量统计。
- **用量统计**：区分实际返回的 usage、纯文字估算与含图未知请求，不混算。
- **界面适配**：四套主题（白/黑/墨绿/浅蓝）与 100%–180% 缩放，偏好持久化。

## 目录结构

| 路径 | 说明 |
| --- | --- |
| `tools/ai-bridge/` | Go 本机桥接服务（HTTP/SSE、存储、提示词、用量、协议适配）与自动化测试 |
| `tools/ai-bridge/selector-app/` | QuickJS MiniApp 源码与离线渲染回归测试 `tests/render.test.js` |
| `tools/ai-bridge/config.example.json` | 渠道配置模板（填写自己的 API Key，勿提交真实密钥） |
| `apps/ai-model-selector/` | 已构建可直接安装的 MiniApp 包 `ai-assistant-v2.2.1.amr` |
| `reports/` | 排版、主题缩放与桥接实测报告 |
| `docs/使用说明.md` | 设备端使用说明 |


## 构建与测试

Go 桥接（Linux arm64 静态二进制）：

```powershell
cd tools/ai-bridge
go test -count=1 ./...
$env:CGO_ENABLED='0'; $env:GOOS='linux'; $env:GOARCH='arm64'
go build -trimpath -ldflags '-s -w' -o qt-bridge-linux-arm64 .
```

MiniApp 渲染回归测试（仅需 Node 20，无第三方依赖）：

```powershell
node tools/ai-bridge/selector-app/tests/render.test.js
```

MiniApp 打包使用 `aiot-vue-cli`：在临时 staging 目录复制 `selector-app` 与 `falcon-ui` 到 `node_modules/falcon-ui`，再执行 `aiot-vue-cli build -c -q -p -d <staging>`。安装到设备后需重启 `/usr/bin/miniapp` 运行时并启动应用；桥接二进制替换后由应用自动拉起。

## 隐私说明

公开仓库不含任何 API Key、设备序列号、用户答疑历史、用量数据、原始设备日志或备份。真实密钥只保存在设备本地的 `config.json`（权限 0600）；`config.example.json` 仅为占位模板。详见 [.gitignore](.gitignore)。

## 许可与边界

本项目仅供个人在自有设备上本地研究与使用。不同模型渠道的 API 配额与计费由对应服务商决定；桥接支持的协议以测试覆盖为准（详见 `tools/ai-bridge/README.md` 的验证边界）。
