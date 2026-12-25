# 扫题解析修复与 AI 答疑桥接

适用设备：有道词典笔 P5，DictionaryPen OS 3.5.0。对象为原「全科答疑」，现名「扫题解析」v1.4.4（appid `8001689233517086`）。原应用、数据与旧日志备份在 `work/question-tutor/device-backup/`，含私有数据只留本机。

## 1. 结论

1. **每天 30 次不是本地限制**：超限文案由有道服务器 `https://pen-math.youdao.com/smart/llm/stream` 的 SSE `event:message` 下发，客户端没有本地计数或拦截。仅改客户端不能增加配额。
2. **多行扫描提前完成是本地计时器缺陷**：已在 `index.js.bin` 修复并实机验证。
3. **回答通道替代方案已落地**：`scanResultNew.js.bin` 只把流式回答基地址改为 `http://127.0.0.1:8787/`，原 App 的扫描、OCR、确认页、结果页全部保留。设备本机 Go 桥接 `qt-bridge` 负责选择模型并回传原 App 能识别的 SSE。
4. **可切回原程序自带 AI**：「AI答疑模型」选择器新增「默认服务 · 原版自带 AI（有道）」。桥接把原 App 的 POST（含原生层携带的登录 Cookie 与 multipart 表单）原样转发到有道原服务，所以行为与次数限制同原版。
5. **新增模型选择器 MiniApp 并已导入第三方 API**：`appid 8005262200000001`，可在默认服务、博瑞图文（7 个模型）、WorkBuddy 公网网关（`deepseek-v4.1-flash`）和本地演示之间切换；每次答疑读取当前选择，无需重启。两个第三方渠道的 Key 仅存在设备 `config.json`（0600），未写入仓库/文档/日志；当前选择 `borui/gpt-6-luna`，用户已实机确认扫题页面显示新模型回答。未配置 API 的预置提供商已按要求删除。
6. **模型思考强度可选**：选择器新增「思考强度」一行（自动、关闭、低、中、高、超高、极限），按当前模型实际支持的档位显示并写入 `effort.json`；桥接 v2.3 在请求中按需发送 `reasoning_effort`。博瑞图文与 WorkBuddy 均已探查并实测，默认恢复为「自动」。
7. **深色主题界面**：选择器改为深色配色（深墨绿底、青绿选中态、琥珀思考强度选中态），页面四周与内容区留有小边距和圆角；实机截图确认文字清晰、布局完整。
8. **完整扫描图进入多模态模型**：v3.0 起不再把原 App 上传的 `imageUrls` 丢掉只发 `qtext`，而是把本次扫描产生的全部图片解码为 Base64 data URL 交给支持视觉的模型，并注入专业搜题系统提示词。真实纸面两次扫描确认桥接收到原生扫题的两张完整条带（含题干、公式、选项），模型输出正确选项并解析了两张图的重叠关系。v3.2 同时修复公式显示：原生答案页不识别 `$...$`/`\(...\)`，桥接缓冲未闭合公式并转成原版实际使用的 `<latex .../>` 富文本标签。

## 2. 原限制证据

旧日志 `work/question-tutor/device-backup/logs/DictPen_20261221_201549.log`（本地私有）：

- 第 16955 行附近：请求 `POST https://pen-math.youdao.com/smart/llm/stream`；正常响应为 `event:begin` → `event:message` 增量 → `event:end`。
- 第 17025/17026、18339/18340 行：超限时服务器在 `event:message` 返回「今天的答疑次数已达上限30次，睡个好觉，明天再来挖掘新的智慧吧。」
- 首页 `getUserQuestionInfo` 的 total=3/remain=3 是追问老师额度，不是扫题 AI 的 30 次。

## 3. 多行扫描补丁

真正负责扫码计时的是首页 `index.js.bin`，不是确认页 `scanConfirm.js.bin`。原逻辑：每次 OCR 图片回调清除旧计时器并按 3 秒设一个跳转 `scanConfirm` 的闭包；`ocrStartChanged` 开始新一行时没有取消旧计时器，闭包也不判断 `isScanning`，所以下一行尚未扫完就可能跳走。

在 `work/question-tutor/toolsrc/qjspatch.exe`（基于 QuickJS 2020-07-05 的本地构建工具）中修改原字节码，未手工改文件头：

- `ongetOcrImage` 的定时器 `3000` ms → `10000` ms（给最后一行留足 OCR/停顿时间）。
- 3 秒到期闭包头部加 guard：`this.isScanning; if_true8 → return_undef`。扫描进行中即使旧计时器到期也直接返回；下一行图片回调重新计时。
- 原文件大小 42,555 字节；补丁后 42,563 字节。`manifest.json` 对应 size/md5 同步更新。

补丁产物与原件均在 `apps/question-tutor/`。设备上修改后的 md5：`index.js.bin aeb010f4fa23bbcff5a35ed8df520031`；`scanResultNew.js.bin 310d4f7a5a53f298133667ee2a4ab3b4`。

## 4. AI 回答桥接

### 4.1 请求改道与原生协议

`scanResultNew.js.bin` 构建请求处唯一的基地址 atom 从 `https://pen-math.youdao.com/` 改为 `http://127.0.0.1:8787/`，实际请求为 `POST http://127.0.0.1:8787/smart/llm/stream`。原生 `YAppSSE` 实际发送 `multipart/form-data`，字段 `deviceSku`、`imageUrls`、`qtext`、`sn`，并带 `Accept: text/event-stream`、`Cookie: DICT_LOGIN,DICT_SESS…`。

解析器关键坑：原生日志级解析按字面匹配 `event:begin`、`event:message`、`event:end`、`data:`，**冒号后不能有空格**；否则 App 只在流末收到合成的 `{"event":"success"}`，页面表现为空白。现在桥接输出无空格的原生格式：`begin` 负载 `{"showAnswer":true}`、`message` 负载 `{"type":"text","content":"..."}`、`end` 负载 `[DONE]`。

### 4.2 多渠道与选择器

`qt-bridge`（`tools/ai-bridge/main.go` + `vision.go` + 内嵌 `prompt.md`，Go 静态 aarch64，版本 3.2）在设备 `/userdisk/p5lab/ai-bridge/` 运行，监听 `127.0.0.1:8787`。其配置 `config.json` 含顶层 `mode`、`max_tokens`、`timeout_seconds`、`system_prompt`、`disable_prompt`、`debug_images` 与 `providers[]`（`id/name/type/base_url/api_key/models[]`，模型可带 `vision`、`efforts`）；完整字段见 `tools/ai-bridge/README.md`。`type` 为 `openai` 时走 OpenAI Chat Completions 兼容流式接口（`Authorization: Bearer <api_key>`）；v2.2 起把逐字增量合并为约 24 字一段再发 App，避免每个字都触发整段 Markdown 重排；v3.0 起遇到未闭合公式会暂存到定界符闭合；v3.2 把公式转为原生 `<latex>` 标签。v2.4 起不再内置任何未配置的厂商，选择器只展示 `config.json` 中已配置的渠道。目前设备上的渠道：

| 渠道 id | 名称 | 预置模型 |
| --- | --- | --- |
| `original` | 默认服务 | `default`（原版自带 AI，无需 Key，走原服务额度） |
| `borui` | 博瑞图文（已配置 Key，当前渠道） | `gpt-6-luna`、`gpt-5.6-luna`、`gpt-6-sol`、`gpt-6.2-sol`、`gpt-6.3-astra`、`gpt-reserve`、`codex-auto-review` |
| `workbuddy` | WorkBuddy 公网网关（已配置 Key，已探查并实测思考强度） | `deepseek-v4.1-flash`（官方思考强度：低/高/极限，默认高） |
| `local` | 本地演示 | `demo`（不调用外部 AI，仅用于链路自检和未配置提示） |

选择器「AI答疑模型」从 `/userdisk/p5lab/ai-bridge/models.json`（不含 Key）读取目录并显示，点选后写 `selected.json`（如 `{"id":"original/default"}`）。桥接每次收到流式请求都重新读取它，故切换下一次答疑即生效。也提供 `GET /api/models`、`POST /api/select`。打开选择器应用会调用原生 `fs.startBridge()`，在桥接未运行时自动拉起，因此重启词典笔后无需电脑，只要打开一次选择器即可恢复；子进程会关闭继承的宿主 IPC 描述符，避免 `miniapp_cli start` 挂起。

### 4.3 默认服务（原版 AI）

选 `original/default` 时，桥接不调用任何第三方：把收到的 POST 原始 multipart 正文、`Content-Type`、`Cookie`、`User-Agent` 转发到 `https://pen-math.youdao.com/smart/llm/stream`，再将上游 SSE 字节流实时回传 App。登录 Cookie 只用于本次本地转发的原生客户端会话，不落盘。原服务器的每日 30 次配额照常生效；若超出会原样显示有道超限文案。

实测：2026-12-22 用 App 发出的真实扫描请求（multipart，含原生 Cookie）经桥接转发到原服务器，HTTP 200，流式返回完整解答 5,431 字节（数学解析，含原版返回的 LaTeX 标签），以 `event:end`/`[DONE]` 正常结束。随后用户切到默认服务在词典笔上实际扫题，确认页面显示真实解析正常。转发失败时桥接以同一 SSE 格式显示原因（HTTP 状态/网络超时）。

### 4.4 已导入的第三方渠道

#### 博瑞图文

用户提供了「博瑞图文」的 OpenAI 兼容接口和 Key；接口地址、Key 与模型配置仅写入设备 `/userdisk/p5lab/ai-bridge/config.json`（仅 root 可读写 0600，内含渠道 `borui` 及 7 个模型），不在报告、源码或日志中复写，并已重启桥接加载。`models.json` 中 `borui` 标记 `available=true`。原先空 Key 的 DeepSeek、百炼、Kimi、智谱、硅基流动五个预置提供商已从设备配置和源码默认列表中删除，不再出现在选择器。

实测结果：通过桥接 `POST /smart/llm/stream` 向 `borui/gpt-6-luna` 提问，HTTP 流式返回 `event:begin` → 2 个 `event:message`（已聚合）→ `event:end`，内容完整（1.7 秒）；随后依次选择该渠道 7 个模型发送「只回复：OK」，7 个都经桥接正常返回（`gpt-6.2-sol` 回复的是提示语「未扫描到具体题目…」而非 OK，但 HTTP/SSE 链路正常）。当前 `selected.json` 已设为 `borui/gpt-6-luna`，用户在词典笔上实际扫描题目并确认，页面显示了新模型回答。真实接口的限额/计费规则以博瑞图文服务方为准，不由本桥控制。

#### WorkBuddy 公网网关

2026-12-22 晚导入用户提供的 WorkBuddy 公网网关渠道（`workbuddy`，模型 `deepseek-v4.1-flash`），接口地址与 Key 只写入设备 `config.json`（0600）。导入时按用户要求未调用测试；随后用户要求探查其思考强度，进行了以下探测并接入选择器：

- `GET /v1/models` 返回：`only_reasoning: true`、`reasoning_default_effort: "high"`、`reasoning_summary: "auto"`、`reasoning_supported_efforts: ["low","high","max"]`、`supported_reasoning_levels: [{"effort":"low"},{"effort":"high"},{"effort":"max"}]`、`max_output_tokens: 128000`、`context_length: 1000000`。
- 逐档发送 `reasoning_effort` 实测：`none` 被接受且推理 token 为 0、正文正常；`minimal`、`low`、`medium`、`high`、`xhigh`、`max` 以及非法值 `banana` 都返回 200 并产生推理内容，耗时与推理 token 没有稳定的单调差异，说明网关对未声明值较宽松，不能据此认为它们都受支持。因此只把官方声明的 `low`、`high`、`max` 写入该模型 `efforts`；选择器显示「自动、低、高、极限」（自动不发送参数，即官方默认 `high`），不暴露未声明的 `none/minimal/medium/xhigh`。
- 桥接集成实测：选择 `workbuddy/deepseek-v4.1-flash`、`effort.json` 设 `max`，发「请用一句话回答：1+1等于几？」；日志记录 `模型=workbuddy/deepseek-v4.1-flash 思考强度=max`，2.85 秒流式返回完整解答（6 个聚合后的 message 事件）；深色界面截图确认 WorkBuddy 下只显示自动/低/高/极限 4 档且「极限」高亮。之后已恢复 `borui/gpt-6-luna` + 自动。

### 4.5 模型思考强度（reasoning effort）

选择器在支持该参数的模型下方显示「思考强度」：自动（不发送字段，使用上游默认）、关闭（`none`）、低（`low`）、中（`medium`）、高（`high`）、超高（`xhigh`）、极限（`max`）。选择保存在 `/userdisk/p5lab/ai-bridge/effort.json`（如 `{"level":"high"}`），桥接每次请求读取；只有当前模型在 `config.json` 的 `efforts` 数组中声明了该档位时才向上游请求体加入 `reasoning_effort`。删除 `effort.json` 或 `auto` 即恢复自动；选择新模型时若不支持原档位，选择器自动改回自动。其他渠道（默认服务、WorkBuddy、未配置的预置渠道等）不会收到该字段。

对博瑞图文 7 个模型逐档探测结果：`low`、`medium`、`high`、`xhigh`、`max` 均被接受；`none` 仅被 `gpt-6-luna`、`gpt-5.6-luna`、`gpt-6-sol`、`gpt-reserve`、`codex-auto-review` 接受，`gpt-6.2-sol`、`gpt-6.3-astra` 不支持并在界面隐藏「关闭」。`minimal` 未提供（`gpt-6-luna` 返回不支持）。经桥接实测：`gpt-6-luna` 在 `xhigh` 下回答「1+1等于2。」约 5.73 秒，日志记录 `思考强度=xhigh`（自动档约 1.7 秒）；`gpt-6.2-sol` 下若文件为 `none` 会自动忽略，日志记录 `思考强度=auto` 且回答正常。界面截图确认 7 个模型双列显示完整，当前 `gpt-6-luna` 时 7 个档位齐全并高亮「自动」，`xhigh` 文件时高亮「超高」。

WorkBuddy 的 `deepseek-v4.1-flash` 在 `config.json` 中声明 `efforts: ["low","high","max"]`，选择器据此只显示自动/低/高/极限；未声明 `efforts` 的渠道不显示思考强度行。

### 4.6 深色界面

选择器采用深色配色：页面底 `#0a100e`，内层面板 `#111a17`，顶栏 `#16221e`，模型选中态 `#1e8a76`，思考强度选中态 `#e0a14a`（深色文字），普通模型卡片 `#1b2823`，说明文字使用低饱和浅灰绿。外层 `.shell` 留有左右约 `0.9vw`、上下约 `1.8vh/1.2vh` 的外边距，圆角 `2.4vh`；正文区 `1.8vh` 内边距，底部提示条独立留白。实机截图确认：博瑞图文 7 个模型双列、7 档思考强度及底部提示均完整显示在 960×266 内；WorkBuddy 渠道只显示 4 档（自动/低/高/极限）。最终选择已恢复博瑞图文 `gpt-6-luna` + 自动。

### 4.7 原生扫码流程与完整图片直传

**先纠正目标形态**：目标设备不是 Android APK 体系，而是 DictionaryPen OS 的原生 QuickJS MiniApp（`/userdisk/miniapp/data/mini_app/pkg/`），不存在可安装的 Android APK、WebView 或 Android SDK。原 App 的扫描硬件、OCR 与答案页都由系统原生能力提供，不能改固件或刷机。字节码反汇编（`qjsdump` 输出，私有 `work/question-tutor` 保留）确认：

- 原生扫题库含 `uploadOcrImage`、`ydstitch_*` 拼图调用；App 页面 `index.js.bin` 通过 `addOcrListener` / `getOcrImage` 轮询接收每次 OCR 图片回调，`ongetOcrImage` 把每张图追加进 `scanImgs`。这是原 App 自带的完整采集/拼接结果，不应另写扫描器。
- 扫码结束后 `index.js.bin` 把 `scanText` 与 `scanImgs` 传给 `scanConfirm`；确认后 `scanResultNew` 的 `requestSseDetails` 把 `qtext` 与 `JSON.stringify(scanImgs)` 作为 `imageUrls` 发给 `smart/llm/stream`。
- 旧桥接只把 `qtext` 送给模型，将 `imageUrls` 丢弃；普通 OCR 文本容易漏掉分式、上下标、图表及扫描区域中未被 OCR 转写的行。这是“只识别中间一行/答案解析不完整”的服务层根因之一；硬件实际采集范围由原生扫描器决定。

**v3.0–v3.2 修复**：

- `vision.go` 在 `auto`/`image`/`joint` 模式下读取全部 `imageUrls`，允许原生 NOS 上传域名（`*.nosdn.127.net` 的 HTTPS 或本地自检用 `data:image/...;base64`），逐张检查 PNG/JPEG/GIF/WebP、记录尺寸与字节数并编码成 `data:image/...;base64,...`，以 `messages[].content[]` 的 `image_url` 发给模型。单次总大小上限 16 MiB，超限提示分题扫描；不跟随重定向、不下载任意域名、不落盘（除非显式 `debug_images:true`）。
- 每张图附统一指令，要求模型按扫描顺序合并重叠图片、阅读全部图片与全部小问，覆盖公式/根式/矩阵/几何图/函数图像/电路受力图/化学结构式和表格；模糊或裁切要指出并提示重扫，不编造条件。
- `auto` 只在模型 `vision:true` 时使用图片；未声明视觉能力的模型自动走 OCR，显式 `image/joint` 则给出可读错误。`joint` 同时附带 OCR 作为辅助并声明与图片冲突时以图片为准；`ocr` 纯文本模式保留。
- 图片或模型接口 400/422 在 `auto` 且存在 OCR 文本时自动回退 OCR 重试一次；仍有错误则通过原生 SSE 显示原因（如 API Key、额度、模型/输入不兼容、超时、截断）。
- 实测所有 7 个博瑞图文模型与 WorkBuddy `deepseek-v4.1-flash` 均能看懂合成算式图 `7 + 8 x 2 = ?` 并输出 `23`（配置仅对实测通过的模型写 `vision:true`）。设备桥接 v3.0 通过本机回环发送真实 OpenAI 兼容视觉请求：`gpt-6-luna` 3.82 秒返回含 `$7+8\times2=\boxed{23}$` 的公式化解析；WorkBuddy 3.32 秒返回带三个解析段落的答案；`vision:false` 时自动模式走 OCR 4.18 秒返回 23；显式 image 模式返回“请切换视觉模型”提示而非闪退。

### 4.8 系统提示词与输出协议

- `prompt.md` 保存用户指定的完整高中全科搜题系统提示词（含题目识别、独立复核、各学科专项、解析结构、Markdown/LaTeX 输出要求）；Go `//go:embed prompt.md` 将其嵌入二进制，作为独立 `system` 消息置于请求首位。`disable_prompt:true` 可关闭，自定义 `system_prompt` 可覆盖，留空恢复默认。
- 请求仅带 `model/messages/max_tokens/stream` 与按模型声明的 `reasoning_effort`，不再强制发送 `temperature`，避免推理模型拒收不兼容参数；`max_tokens` 默认 8192，`timeout_seconds` 默认 300。
- 流式解析兼容 SSE `data:`（含 `delta.content`、非流式 `message.content` 包裹），按约 24 字聚合后发原生 `event:message`；识别 `finish_reason=length` 并提示输出上限，未收到正文或流中断均有明确提示。SSE 负载继续采用原生 `YAppSSE` 要求的无空格冒号格式。
- 原生 `scanResultNew.js.bin` 自带 `parseMarkdown`/`renderMarkdown`/`YDRichText` 渲染链，无需也无法在该系统上另装 WebView/MathJax。**实机发现**：v3.0 真实扫描后原生页面把 `$C$`、`$F_1,F_2$` 原样显示；v3.1 首次转换只支持 `$...$`/`$$...$$`，第二次扫描时模型实际输出 `\(...\)` 与 `\[...\]`，独自式 `\[...\]` 与 `\(...\)` 仍原样进入 HTML。查看原版真实 SSE 日志确认原生格式为自闭合 `<latex style="..." value="\breakEverywhere{true} $FORMULA$"/>`（312 个公式全部该形式，单 `$` value），而非美元符 Markdown。v3.2 的 `nativeMath` 统一支持 `$...$`、`$$...$$`、`\(...\)`、`\[...\]`，在流式缓冲安全闭合后转成上述 `<latex .../>`，并转义 `&"<>`；公式外保留 Markdown。此机制在 Go 单元测试覆盖四种定界符、HTML 属性和跨块闭合；设备端最终视觉复核待用户方便时再扫一题（用户要求尽量减少实机测试后已停止继续扫描）。

## 5. 验证记录

| 项目 | 证据 |
| --- | --- |
| 原包备份与恢复件 | `work/question-tutor/device-backup/…/`；正式归档 `apps/question-tutor/original/` |
| 扫描补丁可加载 | 重启运行时 `miniapp_cli start … index` 返回 `ret=0`，首页正常、无字节码语法/引用异常 |
| 多行扫描实测 | 设备日志 `DictPen_20261222_scan-test.log`（私有）：07:45:29–07:45:47 连续 8 次 `headButtonRelese`，07:46:15 提交并正常跳转确认页/结果页；之前 3 秒问题未再复现（用户确认可用） |
| 桥接链路 | 桥接日志 07:46 收到真实 App multipart 请求（8 张累积图，qtext 222 字），07:47 收到单题请求（2 图，40 字） |
| 原版 SSE 显示 | 首次空白→修正冒号空格后，用户实测扫描显示「本地演示」提示正常 |
| 默认服务 | 选择器显示「默认服务 · 原版自带 AI（有道）」且标记当前；真实请求经桥接返回 HTTP 200/5,431 字节真实解析；用户再实机扫题确认页面真实解析正常 |
| 选择器应用 | 设备截图验证首屏渠道切换、默认服务选项/状态；`models.json`/`selected.json` 动态切换通过接口验证；杀桥接后打开应用自动恢复 `qt-bridge` 并 `pong` |
| 博瑞图文真实调用 | 导入配置后 7 个模型均经桥接有流式返回；`gpt-6-luna` 实测合成题与实机扫描题回答正常，用户确认页面显示新模型回答 |
| 思考强度（博瑞图文） | 接口逐档探测 + 桥接日志 `思考强度=xhigh` 且耗时 5.73 秒；`gpt-6.2-sol` 的 `none` 自动忽略；选择器截图确认双列 7 模型、7 档选项、自动/超高高亮正常 |
| WorkBuddy 公网网关 | `/v1/models` 返回官方 `reasoning_supported_efforts=["low","high","max"]`、默认 `high`；写入 `efforts` 后目录显示 3 档；桥接实测 `max` 返回完整答案（日志 `思考强度=max`）；截图确认只显示自动/低/高/极限且极限高亮 |
| 深色主题与边距 | 实机截图确认深色界面、圆角外壳、四周留白、文字对比度正常；博瑞图文与 WorkBuddy 两种模型列表均无裁切 |
| 清理未配置提供商 | 设备配置删除 `deepseek`、`dashscope`、`moonshot`、`zhipu`、`siliconflow`；桥接 v2.4 不再内置；`/api/models` 与选择器截图确认只剩默认服务、博瑞图文、WorkBuddy 公网网关、本地演示 4 项，当前博瑞图文为 2/4 |
| v3.0 视觉能力探测 | 合成算式图逐一请求 7 个博瑞图文模型 + WorkBuddy，全部返回 `23`；据此仅在实测通过的模型写 `vision:true` |
| v3.0 多模态与提示词 | 本机宿主测试：auto 图片直传 `gpt-6-luna` 3.82 秒，流式含 `## 答案`、`$7+8\times2=\boxed{23}$`；WorkBuddy 3.32 秒详尽解析；多图请求正确附带 2 张；单元测试覆盖模式选择、data URL 图片构造、公式闭合、外域拒绝、错误解析 |
| v3.0 设备桥接与回退 | 词典笔 v3.0 经回环测试：`识别模式=image`、`扫描图 1/1 image/png 420x140 bytes=4514`、SSE 完整；`vision:false` 时自动改用 OCR 并正确回答；显式 image 模式给出可读错误不崩溃 |
| v3.0 真实纸面扫描（第 1 次） | 用户实际扫第 11 题，桥接收到 2 张原始 JPEG 条带 `1012×140`、`876×140`（78,168 / 63,803 字节）；两张图分别包含题干前段和后半段+选项，重叠处为第二行；模型按全部图片作答，正确读出双曲线、焦点、切线及四个选项并回答 B、D。截图显示原生页未渲染 `$`，证明用原生 `<latex>` 标签适配是必要的 |
| v3.1 第二次真实扫描 | 用户重扫同题，桥接收到 2 张条带 `1087×140`、`935×140`（85,710 / 65,707 字节），模型输出 `\[...\]`/`\(...\)` 形式公式；设备日志 `renderMarkdown markdownStr=` 与 `markdownStrParsed=` 留下原始字符串，确认 v3.1 只识别 `$` 不足，从而依据原版真实响应样本补全定界符 |
| v3.2 原生公式转换 | 从原版真实日志提取 312 个 `<latex .../>` 标签（全部单 `$` value，`\breakEverywhere{true}`）；`go test ./...` 通过（4 类定界符、转义、自动模式、公式闭合、外域拒绝等）；部署 v3.2 后关闭 `debug_images` 并清理调试图。最终页面视觉复核尚未进行（按要求不再增加实机扫描频率） |

## 6. 使用、恢复与已知边界

- 重启词典笔后打开一次「AI答疑模型」即自动启动桥接；选「默认服务」= 原版有道 AI，仍受每日 30 次限制；选「博瑞图文」或其他第三方渠道 = 用你配置的 Key，不再经过有道 AI 限额（扫描/OCR 仍走原 App 网络）。当前默认选择为 `borui/gpt-6-luna` + 思考强度「自动」。
- 配置方法：将 `config.json` 放到 `/userdisk/p5lab/ai-bridge/config.json`（权限 600），可只写需要的渠道；`api_key` 不写入源码/文档/日志。当前博瑞图文与 WorkBuddy 的 Key 只在设备该文件中，本机临时配置文件已删除。改完结束旧桥接进程后打开一次选择器即可重启；`bridge.pid` 不随自动拉起更新，不要依赖它。
- 思考强度：在「AI答疑模型」点选档位即写入 `effort.json` 下一次答疑生效；只有 `config.json` 的模型项带 `efforts` 数组时才显示选项并发送 `reasoning_effort`，档位必须真实受模型支持。
- 识别模式与提示词：修改 `/userdisk/p5lab/ai-bridge/config.json`（0600）中的 `mode`（auto/image/joint/ocr）、`max_tokens`、`timeout_seconds`、`system_prompt`/`disable_prompt` 后重启桥接。选择器只管理系统模型与思考强度，不编辑提示词。`debug_images` 默认关闭；仅在排查扫描范围时临时设为 `true`，图片保存在 `debug-scan/`，排查后须关闭、重启并删除该目录。
- 已知限制：目标为 QuickJS MiniApp，不能提供 Android APK 或重写固件；未实现 WebView/MathJax、自定义 HTML 渲染器、上游多协议的 Responses/Anthropic/Gemini 适配、流式手动中止/重新生成按钮；这些不属于现有原生应用可直接复用的能力。默认服务仍受原服务器每日 30 次限制；第三方视觉能力与计费以各服务方为准。硬件未采集到的屏幕外区域无法由软件恢复，最终可读性依赖原生图片质量与模型视觉能力。
- 恢复原版 App：推送 `apps/question-tutor/original/` 下的 `index.js.bin`、`scanResultNew.js.bin`、`manifest.json` 回 `/userdisk/miniapp/data/mini_app/pkg/8001689233517086/b/`，再重启运行时。恢复后不再有扫描等待补丁、模型桥接和选择器调用。
- 扫描补丁边界：最后一行松开后空闲等待由 3 秒改为 10 秒才自动跳确认；扫描进行中不跳。没有改动原 OCR/上传/额度逻辑。若未来 App 升级覆盖 module，需要重做补丁。
- 选择器为独立 MiniApp；原「扫题解析」页面内没有嵌入该列表（保持原只读字节码改动最小）。模型切换在当前选择器应用中完成。
- 日志/备份含题目、Cookie 等私有信息，只留本机，不公开。
