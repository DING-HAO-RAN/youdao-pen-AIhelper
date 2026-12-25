# AI学习助手 v2 与桥接 v4 实测报告

日期：2026-12-23（Asia/Shanghai）。目标设备：有道词典笔 P5，DictionaryPen OS 3.5.0，aarch64，960×266 横屏，临时 root ADB（收尾已撤销）。平台不是 Android，因此没有 APK；交付物为本机 Go 桥接二进制与原生 QuickJS MiniApp。

## 1. 交付物

| 文件/目录 | 说明 |
| --- | --- |
| [qt-bridge-linux-arm64](../tools/ai-bridge/qt-bridge-linux-arm64) | 桥接 v4.0，Linux arm64 静态，6,750,360 字节；源码在 [tools/ai-bridge](../tools/ai-bridge) |
| [ai-assistant-v2.0.0.amr](../apps/ai-model-selector/ai-assistant-v2.0.0.amr) | 「AI学习助手」v2.0.0，appid `8005262200000001`，77,047 字节；覆盖安装保留原通道 |
| [tools/ai-bridge/selector-app](../tools/ai-bridge/selector-app) | MiniApp 源码（页面、4 个渲染/视图组件、`utils/markdown.js`、`utils/api.js`、`utils/input.js`、`native/fs_plugin.c`） |
| [桥接说明](../tools/ai-bridge/README.md) | 当前 API、配置、存储、用量口径、构建与边界 |

设备侧：`/userdisk/p5lab/ai-bridge/qt-bridge` 已更新为 v4.0；MiniApp 已安装；临时探针 App `8005262200000099` 已卸载；测试历史、用量、提示词/设置改动已清空，原始 `config.json`、`selected.json`、`effort.json` 已恢复。

## 2. 本轮实现

- 桥接新增独立存储（JSON）、历史 CRUD/搜索/排序/裁剪、原图压缩与读取、多轮上下文、重新生成版本、补充要求、取消保留部分内容、中断恢复、追加扫描；新增实际/估算/未知分离的 Token 用量（按来源/模型/功能/时间，幂等、超 30 天聚合，独立于历史）；新增 15 个可编辑/启停/恢复的内嵌提示词模块与作文/学科分类；新增 `openai`（含 stream usage）、`responses`、`anthropic`、`gemini` 四协议适配；新增 `/api/chat/*`、`/api/history/*`、`/api/usage*`、`/api/settings`、`/api/prompts*` 接口。
- 原生 `fs` 插件新增 `fs.api`：由 aarch64 原生代码访问 `127.0.0.1:8787`，桥接未启动时双 fork 拉起；返回 `{status, body}` Promise。
- MiniApp 重做为五栏「提问 / 答疑记录 / 用量统计 / 模型 / 设置」；原生 `global.Global().startTextEdit` 多行输入；流式显示原始文本、结束才解析 Markdown；自研 LaTeX 节点渲染（分式、根式、上下标、向量、矩阵/方程组、常见运算符）避免 `<latex>` 空渲染；原图通过本地 HTTP `<image>` 加载与全屏查看；模型页保留原渠道/模型/思考强度逻辑。

## 3. 验证结果

### 3.1 Host 自动化

`go test ./...` 全部通过（约 2–3 秒）。新增 `api_test.go` 使用 Host 假上游完成：文字提问→历史落盘→actual 用量；多轮追问携带原题/上一轮/追问提示词且不增历史条数；重新生成不携带旧回答并新增版本；删除历史/清空历史不改变用量；作文自动分类与 `essay` 功能桶及英语应用文手动模式；图片请求 400 后自动 OCR 重试（两次尝试分别记 unknown/actual）；取消保留部分内容并记 cancelled；无 usage 的纯文字估算与含图请求记 unknown 且不混入实际；追加扫描 SSE 与当前会话合并；原生 SSE 公式转换与持久化；用量重置需 confirm。原有存储/协议/提示词/视觉测试继续通过。

### 3.2 真机：真实模型网关

- 部署 v4.0 后，经设备桥接向当前真实模型发起纯文字提问，`stream_options.include_usage` 被上游接受，返回并显示真实用量：prompt 1443、completion 5、total 1448，`actual` 计入，历史与用量接口一致。
- 随后进行带真实题图（f(x)=x^3−3x）的请求时，博瑞图文网关在当前环境不可达：桥接日志为 `dial tcp 222.174.141.210:20080: connect: no route to host`；主机也连接超时。因网络/上游不可达，**真实模型的带图、作文、多轮追问、真实用量多来源/多模型对比未完成**；该失败记录为 `unknown` 用量并保留在历史（随后清除）。这不属于桥接逻辑错误，但属于未完成的真实模型验收边界。

### 3.3 真机：临时本机模拟上游的 MiniApp 全流程

由于上述私有网关不可达，为验证设备 App/原生库/桥接端到端，用临时 aarch64 Go 模拟上游在设备 `127.0.0.1:18999` 返回 SSE 与 usage；临时将设备 `config.json` 改为仅该渠道并选择它，测试后**已停止/删除模拟程序并恢复原配置（MD5 核对一致）与测试数据**。在此条件下实测：

- 安装并在 P5 上启动「AI学习助手」：首页、模型页、设置页、用量页、记录页与二次确认弹层均正常渲染，960×266 无裁切（按钮通过等宽 flex 适配）。
- 原生输入：提问页点击输入框弹出 P5 系统键盘；点击字母、选择候选词、点确认后回调成功，草稿框更新为输入文字（实测「其」）；设置/追问使用同一 `openTextEdit` 封装。
- 模型页保留渠道切换、双列模型、选中高亮与思考强度档位；设置页可打开提示词查看、编辑/停用/恢复按钮；历史记录页显示摘要、缩略图（真实图像存储可读）、状态与操作；用量页实际/估算/未知分列，展示 7 次请求 actual 4,660 tokens 及来源/模型/功能、明细（含 1 张图请求的 512→186=698）。
- 文字会话（模拟上游纯文字）→ 历史新增；回答流式期间显示原始 Markdown 文本与「停止生成」按钮，结束后切换为 Markdown 渲染；标题/列表/加粗/列表/引用、行内 `$...$`、行间 `$$...$$`、分式、根式、上下标、`cases` 方程组、向量与 `\overrightarrow` 均正确显示，未出现 tofu（`\mathbb{R}` 改为 ASCII R 后）或明显错位。
- 快捷追问：点击「详细解析」弹出系统键盘并预填文本，点击「发送」后桥接收到 `followup`（历史仍为同一会话、消息增加、用量新增 actual 请求），完成后自动滚动到最新回答。`重新生成`生成新版本（流式截图可见原始 Markdown + 停止按钮），`追加扫描`调用 pending 后显示黄色提示条；随后以 JSON `POST /smart/llm/stream` 模拟原生扫描，SSE 返回 `event:begin/message/end/[DONE]`，会话从 1 张图增为 2 张图、消息增至 8、轮次与用量增加、pending 清除；App 刷新后提示条消失并保持最新内容。
- 原图查看：在带图会话点击「查看扫描原图（1）」，全屏查看层通过 `http://127.0.0.1:8787/api/history/image?...` 成功加载并显示 720×180 合成题图。
- 自动滚动：以 `this.$page.$dom.scrollToElement($refs.chatBottom)` 实现，在长回答打开与追问后均自动定位到末尾；用户上滑/下滑 `scroller` 正常。

### 3.4 未在真机验证/已知边界

- `responses`、`anthropic`、`gemini` 仅有 Host 假上游单测，无真实网关/设备真机实测。
- `original/default` 原版转发（pass-through Cookie）未在本轮真机复测；其逻辑保持旧版。无真机验证的还有：真实第三方上游的图片检索/多图视觉、真实语文/英语作文输出质量、真实模型多轮上下文。
- 实测中设备私有网关不可达，因此真实模型多轮/作文未完成；已如实记录，不把模拟上游结果当作真实模型效果。
- 自研 LaTeX 仅覆盖高中常见子集；未知命令降级为可读文本，复杂环境/宏包可能不理想；高级显示公式过宽时采用横向 `scroller`。
- 原全科答疑「答疑记录」页依赖云端列表/原生 persontutorManager，未改；本应用历史为独立本地记录，两者不互通。
- 含图无 usage 请求只记 unknown，不估算视觉 token；Anthropic/Gemini 等协议口径为按字段推导，真实网关可能只返回部分字段，此时标记 partial。
- 原图加载依赖桥接服务在本机运行；若服务被杀，进入带图记录会在 `fs.api` 自动拉起桥接后加载（首次可能需等待）。

## 4. 已执行清理

- 设备：卸载临时探针 `8005262200000099`；删除模拟上游、测试原图、临时 `/tmp/*.png` 抓图、`debug-scan/`、`last-request.json.debug`、`/userdisk/Favorite/all.amr`；清空测试历史/用量、恢复默认提示词与设置；原 `config.json`/`selected.json`/`effort.json` 恢复且校验 MD5。
- 主机：删除 `<build-staging>`（staging、构建日志、截图、模拟上游、临时备份、测试图）；保留 `<device-backup>` 原始设备备份。临时解锁标记 `/tmp/.adb_auth_verified` 在全部工作在完成后删除并撤销 `adb forward`（见根使用说明的授权收尾）。

## 5. 后续建议（可选）

1. 在可访问真实网关的网络下补做真实带图、作文、多轮和用量多来源/多模型回归；`pip`/`gemini`/`anthropic` 需要真实端点对齐字段。
2. 如需恢复原版默认服务，先在可访问 `pen-math.youdao.com` 的网络下实测 `original/default`，确保 Cookie 不落盘与流式转换无回归。
3. 对常见模型按真实 tokenizer 校准字符估算（仅影响无 usage 的纯文字估算，不影响实际值）。
