# AI 学习助手与桥接 v4.1（qt-bridge）

词典笔 P5 上的本机 AI 答疑：保留原「扫题解析」的扫描、OCR、确认和答案页，把原生扫题请求接到本机 `127.0.0.1:8787` 的 `qt-bridge`；另由「AI学习助手」MiniApp（原「AI答疑模型」）提供文字输入、多轮追问、语文/英语作文专项、历史记录、提示词编辑与独立 Token 用量统计。目标平台是 P5 的 aarch64 Linux + QuickJS MiniApp，**不提供 Android APK**。

## 1. 当前功能

- **扫题通道**：`POST /smart/llm/stream` 接收原生 App 的 multipart/JSON/urlencoded 请求；下载全部图片、保存原图、调用当前选择模型流式回答；文字回答转成原生 `event:begin` / `event:message` / `event:end`（冒号后不留空格）SSE，公式统一转成原生 `<latex style="..." value="\breakEverywhere{true} $FORMULA$"/>`。约 24 字聚合、未闭合 `$`/`$$`/`\(`/`\[` 缓冲；截断/断流保留已收内容。
- **文字与多轮**：`/api/chat/start`、`/followup`、`/regenerate`、`/cancel` 使用后台 Job，客户端断开不影响生成；轮询 `/api/chat/job`。多轮会带原题、之前的问答与当前追问；重新生成不把旧回答当上下文，可附补充要求。上下文采用确定性裁剪（保留首题与最近 6 条完整，较早助手回答截 500 字，再裁中间轮）；不做隐藏的模型摘要调用。
- **追加扫描**：App 中设置待追加会话后，下一次原生扫题会作为该会话的 `append_scan` 追问加入，不新建历史记录；扫描完成回到 App 刷新即可继续。待追加 15 分钟过期。
- **本地历史**：JSON 文件存储（无 SQLite），默认上限 500 条，可在设置 1–500；升级时旧版没有 `schema` 的 `settings.json` 中旧默认 100 会一次性提升到 500，其他自定义值保持不变。保存原始扫描图（小图保留原字节，较大图重编码）、所有回答版本（重新生成不会覆盖旧版）、错误和中断状态。搜索覆盖标题、学科、OCR、文字与答案全文；支持按更新时间/创建时间排序、单条删除与清空。被中断的 `generating/queued` 版本在桥接重启后转为 `interrupted` 并保留已收部分；运行中 Job 仍可用时，重开 App 会继续轮询。
- **Token 用量（独立于历史）**：按来源（渠道/基础地址）、模型、功能、请求尝试分别累计；删除/清空历史不影响用量，重置用量不影响历史。支持今日/7天/30天/全部/自定义日期范围与筛选。超过 30 天的逐条明细会聚合进每日统计（保留来源/模型/功能维度）。
  - `actual`：上游明确返回 usage；`partial`：只返回部分字段，只使用返回的部分；`estimated`：无 usage 且不含图片的纯文字请求，按字符启发式估算并单独显示，**不计入实际 Token**；`unknown`：含图片但无 usage、请求失败/取消等，只计未知请求数，不猜数值。
  - 用量口径：OpenAI Chat 读取 `prompt_tokens/completion_tokens/total_tokens`，`cached_tokens` 仅作输入缓存子集、`reasoning_tokens` 仅作输出推理子集；Responses 读取 input/output/total 及 details；Anthropic Prompt 含 `input_tokens + cache_creation_input_tokens + cache_read_input_tokens`，Completion=`output_tokens`，快照覆盖不重复累加；Gemini Prompt=`promptTokenCount`（已含缓存），考虑 `thoughtsTokenCount` 与 candidates。上游 usage 缺失时按请求图片与协议区分估算/未知。统计仅代表本应用能记录到的请求，不代表 API 账户的其他消耗。
- **提示词**：15 个内嵌模块：`global`、7 个学科、`task_solve`、`task_followup`、语文作文写作/60 分制批改、英语应用文（双版本）/读后续写/作文批改。按任务与学科组合注入，不把所有作文/学科提示词同时塞入请求。用户可查看、编辑、启用/停用、单项或全部恢复默认，也可设置长期要求；当前追问/补充要求优先。`config.json` 的 `system_prompt` 仍可作为 `global` 覆盖（不含 Key）。
- **多协议渠道**：`type: openai`、`responses`、`anthropic`、`gemini`（另保留 `demo` 与 `original` 默认服务）。`protocol` 为空时按 `type` 判断。OpenAI Chat 默认请求 `stream_options.include_usage`，可用 `stream_usage: false` 关闭；Responses/Anthropic/Gemini 已通过 Host 假上游测试，尚未在 P5 上接真实第三方网关。
- **原版默认服务**：选择 `original/default` 时，原生扫题把原始 multipart 正文、`Content-Type`、当次 Cookie、UA 转发到 `https://pen-math.youdao.com/smart/llm/stream`，Cookie 不落盘；每日 30 次限制仍由原服务器控制。**原版转发本次未在真机复测**（真实网关当时不可达）；v4 仅保持该逻辑不变并记录为未知用量。

## 2. 设备文件与配置

运行时目录 `/userdisk/p5lab/ai-bridge/`：

| 文件/目录 | 作用 |
| --- | --- |
| `qt-bridge` | aarch64 静态可执行文件（Go 1.23，无 CGO） |
| `config.json` | 渠道、接口地址、API Key、模型能力；权限 600，不入库 |
| `models.json`、`selected.json`、`effort.json` | 公开模型目录、当前模型（如 `{"id":"borui/gpt-6.2-sol"}`）、思考强度（默认 auto） |
| `data/history/<session>.json` | 会话、消息、版本、来源快照（原始 Markdown） |
| `data/history/images/<session>/<image>.<ext>` | 原图（≤360 KiB 保留原字节；较大的 JPEG 重编码 q88，PNG 取更小的无损重编码，其他原样；>8 MiB 拒收） |
| `data/settings.json`、`data/prompts.json` | 历史上限、长期要求；提示词启停/自定义内容和覆盖标记 |
| `data/pending_append.json`、`data/usage/usage.json` | 待追加扫描会话；用量明细与每日聚合 |
| `bridge.log`、`debug-scan/` | 运行日志；`debug_images: true` 时才临时保存扫描图，排查后删除 |

`config.json` 顶层常用字段（完整示例见 `config.example.json`）：

| 字段 | 说明 |
| --- | --- |
| `providers[]` | `id`、`name`、`type`、可选 `protocol`、`base_url`、`api_key`、`headers`、`models[]`；模型含 `id`、`name`、`vision: true|false`、可选 `efforts` |
| `mode` | 原生扫描默认识别模式 `auto`/`image`/`joint`/`ocr`；`auto` 仅对声明 `vision: true` 的模型直传原图 |
| `max_tokens`、`timeout_seconds` | 默认 8192、300 秒；`timeout_seconds` 同时作为桥接 HTTP 客户端超时 |
| `stream_usage` | 默认 `true`；OpenAI 请求 `stream_options.include_usage` |
| `disable_stream` | 默认 `false`；`true` 时向上游请求非流式 |
| `data_dir` | 可选；默认 `<state_dir>/data` |
| `state_dir` | 默认 `/userdisk/p5lab/ai-bridge` |
| `system_prompt`、`disable_prompt` | 兼容旧配置：`system_prompt` 作为 `global` 提示词覆盖；`disable_prompt: true` 不发系统提示词 |

原生插件 `libs/libjsapi_fs.so` 在原有 `fs` 导出外新增 `fs.api(method, path, body?)`：同步连接本机 `127.0.0.1:8787`（HTTP/1.1、Connection: close、30 秒超时、8 MiB 上限、支持 chunked），返回 Promise `{status, body}`；连接失败时会先按原有 `startBridge()` 双 fork 方式拉起 `qt-bridge` 并重试。这样 QuickJS 页面无需 fetch/XHR，也不访问外网。

## 3. HTTP API（本机 127.0.0.1:8787）

- `GET /api/status`：版本、会话数、时间。
- `POST /api/chat/start` `{text, images?(data URL 数组), task_mode?, mode?}` → `{session_id,job_id,message_id,user_message_id,version_id,status}`。
- `POST /api/chat/followup` `{session_id,text,images?,task_mode?,mode?}`；生成中返回 409。
- `POST /api/chat/regenerate` `{session_id,instruction?,task_mode?,mode?}`：追加新版本并设为活动；`instruction` 写入最后一条用户消息的补充要求。
- `GET /api/chat/job?id=`：状态、原始 Markdown、错误、任务/学科/模型；桥接重启后不存在的任务返回 404，App 转向本地历史恢复。
- `POST /api/chat/cancel` `{job_id}`；`POST/DELETE /api/chat/append-scan` `{session_id}`。
- `GET /api/history/list?query=&sort=&limit=&offset=`（sort：`updated_desc`/`updated_asc`/`created_desc`/`created_asc`）；`GET /api/history/get?id=`；`GET /api/history/image?session_id=&image_id=`（原图二进制）；`POST /api/history/delete {id}`；`POST /api/history/clear {confirm:true}`。
- `GET /api/usage?range=today|7d|30d|all|custom&from=&to=&source=&base_url=&model=&feature=`；`GET /api/usage/records?limit=&...`；`POST /api/usage/reset {confirm:true}`。
- `GET/POST /api/settings`：历史上限（1–500，默认 500）、长期要求（≤4000 字）；响应不含密钥。
- `GET /api/prompts`、`POST /api/prompts/update {id,enabled?,content?}`、`POST /api/prompts/reset {id?}`。
- 保留 `GET /ping`、`/api/models`、`POST /api/select`、`POST /smart/llm/stream`。原生扫描使用全部页面图片，不丢多张条带。

## 4. MiniApp「AI学习助手」v2.2.0

源码在 `tools/ai-bridge/selector-app/`，交付包 `apps/ai-model-selector/ai-assistant-v2.2.0.amr`（90,690 字节，appid `8005262200000001`，覆盖安装保留原通道及用户数据；已实机安装验证）。左侧栏：提问、答疑记录、用量统计、模型、设置；适配 960×266。旧版 `ai-assistant-v2.1.0.amr` 与更早的包留档在同一目录。

- **界面缩放与主题（v2.1）**：默认缩放 **150%**（`zoom: 1.5`），设置页「界面缩放」按 10% 调节，范围 **100%–180%**；缩放通过根容器的 `transform: scale(z)` 对整个界面（字体、按钮、图标、公式）统一放大，布局尺寸按 `960/z × 266/z` 计算，外层 viewport 使用当前主题背景；Falcon 内联样式必须写 `'transform-origin': '0 0'`（camelCase 不生效）。`theme.js` 提供四套主题：`white`（白配色）、`black`（黑配色）、`green`（墨绿配色，默认）、`blue`（浅蓝配色）；颜色采用集中调色板 + 各组件响应式内联样式，因 Falcon 构建器不支持 CSS `var()`（变量声明被忽略、`var()` 属性被拒绝）且只接受单类选择器，不能用传统 CSS 变量/后代选择器换肤。设置页提供主题色卡与 ± 缩放按钮，改动即时生效并通过原生 `fs` 写入 `/userdisk/p5lab/ai-bridge/ui.json`（`{"theme":"green","zoom":1.5}`），不影响历史与用量。大缩放时提问页、记录列表、用量内容区、设置列表、模型列表、提示词正文等保持原生滚动；公式在浅色主题使用深墨色、深色主题使用浅墨色（`light` prop 沿 RichBlock→InlineRun/MathNode 传递）。删除 `ui.json` 后重启应用即回到默认 150% 墨绿。

- **原生文字输入**：QuickJS 无法使用的 `<textarea>`/`<input>` 已弃用；统一 `import global from 'global'; new global.Global().startTextEdit(JSON.stringify(cfg))`，通过 `textEditFinished.on((uuid,json)=>…)` 回填，`editConfirmed=true` 才采纳文本，`multiLinesEditVisible:true` 提供系统中文/英文/符号/换行键盘。取消不覆盖原内容；回调内不关闭键盘。
- **提问页**：草稿框、清空/发送、6 种任务模式；**会话页**：用户消息（含扫描原图入口）、回答卡片、版本切换、Markdown/LaTeX 渲染、快捷追问、追问、重新生成、补充重答、追加扫描、停止生成、刷新。流式阶段只追加原始文本行，不重复解析全部历史；结束时才解析并保留原地滚动位置。
- **自研渲染（v2.2）**：P5 Falcon 的 `<latex>` 渲染为空，因此用纯 JS 把标准 Markdown 与常见 LaTeX（分式、根式、上下标、希腊字母与运算符、`\left/\right`、向量、`\sum/\prod/\lim`、`bmatrix/pmatrix/cases`、`\text/\mathrm/\mathbb` 等）解析为递归原生节点（分式堆叠、根号覆盖线、上下标缩小、矩阵/方程组）；未知命令保留名称。不依赖 WebView/MathJax/KaTeX。**块级排版**：段落内的单个换行保留为真实换行（不再合并成空格）；`$$...$$` 与 `\[...\]` 无论出现在行首、行中、跨行还是同行闭合后还有文字，都先抽成独占一行的公式块，未闭合时不吞后文；列表项续行归入同一项。**宽度折行**：`src/utils/textwrap.js` 按当前缩放下的容器宽度逐字估算并切分文本片段（英文尽量整词、中文标点避头尾），不再用固定 42 字切片，150%–180% 下不溢出；公式在水平 `scroller` 中避免溢出。**原生字体与格式**：回答区统一使用系统 `OPPOSans` 字体，正文 13.5px/18px（默认 150% 时约 20px/27px，对齐原生答案页的 20px/26px），标题仅略放大并加粗，行距与段距更紧凑。复杂 LaTeX（如大型排版环境）只保证尽力降级可读。
- **全屏查看（v2.2）**：会话页每条 AI 回答头部有「全屏」按钮，打开覆盖整个应用的全屏阅读层，复用同一套 Markdown/公式渲染并支持纵向滚动与主题换色；生成中显示当前流式文本，完成后自动显示排版结果；点「‹ 退出全屏」返回会话。
- **答疑记录页**：搜索、四种排序、总数与上限、原图缩略图、打开继续追问/重新生成、删除与清空（二次确认）；删除按钮加大到 54×34px（默认 150% 时约 81×51px）且与记录打开区域拆成兄弟节点，避免 Falcon 不支持的事件修饰符导致点击无反应；上限 500 条，列表每次加载 100 条并提供「加载更多」直到全部；清空/删除不触碰用量。
- **用量统计页**：顶部累计实际、今日实际、输入、输出、请求次数；范围（今日/7天/30天/全部）；按来源/模型/功能切换；实际与估算分开显示，未知单列；按日趋势；点条目查看最近 60 条逐条明细；重置用量二次确认。
- **设置页**：顶部界面缩放 ± 与四主题色卡；历史上限按 ±10 调节（1–500），点击数字可直接输入 1–500 的整数；长期要求编辑、15 个提示词查看/编辑/启停/单项恢复/全部恢复、重置用量、清空历史，均有独立说明与确认。
- **模型页**：保留原选择器逻辑（渠道切换、双列模型、思考强度、Key 状态显示、立即生效）；原 `fs` 读写 `models.json`/`selected.json`/`effort.json`。
- **原图显示**：`<image resize="contain" :src="http://127.0.0.1:8787/api/history/image?...">` 已在真机验证可加载并全屏查看；历史列表缩略图同源加载。
- **构建**：Node 20 + `tools/aiot-cli/node_modules/aiot-vue-cli/src/cli.js build -c -q -p`。staging 复制 `selector-app` 与 `source/webview-for-miniapp/node_modules/falcon-ui` 到工作区外临时目录（构建后删除）。源码子组件使用相对导入 `../../components/...`、`../../utils/...`；Falcon 编译只接受单类选择器，样式里避免后代/复合选择器；不要使用 CSS `var()`；`template v-for` 可用，但不要在同一元素混用 `v-for` 与 `v-if` 导致节点顺序变化。安装后必须 `kill -9 /usr/bin/miniapp` 重启运行时（或待 guardian 拉起）再启动，确保新 JS 与新原生库生效。

## 5. 构建、部署与测试

```powershell
cd tools/ai-bridge
$env:GOCACHE='<gocache>'; $env:GOPATH='<gopath>'   # 示例：放 C 盘外
go test ./...                     # 桥接单测 + Host 假上游端到端
$env:CGO_ENABLED='0'; $env:GOOS='linux'; $env:GOARCH='arm64'
go build -trimpath -ldflags '-s -w' -o qt-bridge-linux-arm64 .
adb push qt-bridge-linux-arm64 /userdisk/p5lab/ai-bridge/qt-bridge.new
adb shell 'chmod 700 /userdisk/p5lab/ai-bridge/qt-bridge.new; for p in /proc/[0-9]*/comm; do [ "$(cat $p 2>/dev/null)" = "qt-bridge" ] && kill -9 ${p#/proc/} 2>/dev/null; done; mv -f /userdisk/p5lab/ai-bridge/qt-bridge.new /userdisk/p5lab/ai-bridge/qt-bridge'
# 再打开一次 App（或重新发请求）即自动拉起；
# 也可在有日志重定向的环境下手动启动；注意不要在二进制运行时覆盖同名文件。
```

本次验证结果：

- Host：`go test ./...` 全部通过（`api_test.go` 新增全链路：文字/追问/重新生成、作文分类与用量功能桶、图片 400 自动回退（2 次真实尝试分别计量）、取消保留部分内容、无 usage 估算与含图未知、追加扫描、原生 SSE 公式转换与持久化；另原有协议/存储/提示词测试）。
- 真机（v2.0）：在真实配置下验证了文字请求真实 usage 返回（OpenAI 兼容渠道返回 prompt/completion/total actual）；随后该私有上游网关出现 `connect: no route to host`，带图/作文/多轮的真实模型回归在该轮未能完成；改用设备本机临时模拟上游（不联网、结束后已删）完成 MiniApp 全流程实测：系统键盘打开/输入/确认回填、快捷追问、流式原始输出与停止按钮、重新生成版本、自研 Markdown+LaTeX 渲染、扫描原图 HTTP 加载与全屏查看、追加扫描真实接口追加到当前会话、用量统计与明细、提示词查看/设置/模型页渲染、空数据清理。该轮临时模拟配置、程序与测试数据均已清理。
- **v2.1 追加真机验证（2026-12-24）**：默认 150% 下首页、记录、用量、模型、设置均按预期放大，960×266 内无控件横向溢出；设置页 ± 缩放按钮实测 150%→160%→180% 并写入 `ui.json`，重启应用后保持 180% 与主题；100% 下所有内容回到紧凑版布局；四套主题逐一在设置页切换并保存，白/黑/浅蓝在记录、用量、会话、模型页实查，无旧墨绿残留；真实上游返回的 Markdown（一级标题、粗体、行内公式、二次方程求根公式、根式、`pmatrix` 矩阵）在浅蓝与黑色主题的会话页正确渲染且墨色随主题切换。测试临时会话/用量已撤回，只恢复用户原有的 1 条历史与 1 次用量记录；`ui.json` 删除后回到默认 150% 墨绿。
- **v2.2 验证（2026-12-25）**：离线——`go test ./...` 全部通过（含历史上限 500、旧设置迁移、API 校验）；`selector-app/tests/render.test.js` 39 项通过（段落换行、行中/跨行/同行闭合的 `$$` 与 `\[`、未闭合不吞后文、列表续行、公式/标签/代码边界、430/323/754/576px 宽度下的中文折行与标点避头尾、英文整词，以及 `\geqslant`/`\leqslant`/`\hline` 等变体命令不露出命令名）；`aiot-vue-cli build -c -q -p` 构建成功并归档 `ai-assistant-v2.2.0.amr`（90,690 字节，含 `app.js.bin` 143,200 字节 md5 `4656acbbc9c68e01c12769267b6524b3`）；`qt-bridge-linux-arm64`（7,274,648 字节）v4.1。真机（词典笔 960×266，black/1.4）——AMR 覆盖安装并重启运行时后，原有数学会话标题加粗、公式块后文字另起一行、`x,y≥0` 与 aligned 公式中的 `≥` 正常；真实 `gpt-6.3-astra` 文字提问与追问验证了两行分行、独立公式、公式后说明、列表与行内公式；全屏覆盖层可滚动、退出回到原会话；删除按钮确认层可点，确认删除测试会话后 37→36 条且提示用量不受影响；设置页显示 500、点数字弹出键盘预填 500，`/api/settings` 返回 `history_limit:500,max_history_limit:500`，`settings.json` 持久化为 `schema:1,history_limit:500`；临时切 180% 验证首页/历史/会话后恢复 black/1.4。测试会话与测试用量已撤回，用户原有 36 条历史与用量从备份恢复；设备临时文件与 `/tmp/.adb_auth_verified` 已清除。**边界**：未在真机上实测 500 条满载性能，也未逐一复测 160%/170% 缩放（离线覆盖 100/150/180% 宽度；v2.2 真机为 140% 与 180%）；180% 下底部横向快捷指令行最后一个按钮被右边缘裁切（既有布局，回答区正常）；`qtbridge.exe` 未重编；原生扫题页未改。详见 [v2.2 报告](../../reports/AI学习助手v2.2排版与体验修复报告.md)。
- 验证边界：`openai` 协议真实网关仅在不可达前完成一次纯文字实际 usage 验证；`responses`、`anthropic`、`gemini` 仅假上游单测；`original` 转发未真机复测；无 Android APK（P5 非 Android）。

## 6. 其他说明

- **历史位置**：原「全科答疑/答疑记录」页（`record.js.bin`）依赖云端列表与原生 persontutorManager，未改其字节码；本应用的「答疑记录」是独立的本地历史，不能显示或写入旧云端答疑记录。
- **Token 精度边界**：无 usage 的含图请求不估算视觉 token（记 unknown）；Anthropic `cache_creation_input_tokens` 计作 Prompt 与缓存写入子集，缓存读取计入 Prompt；Gemini thought 计入 total 但不冒充 completion；Responses 的 reasoning 只作输出子集；协议字段缺失时 partial。客户端近似字符估算仅针对纯文字且标注 method，不是模型真实 tokenizer。
- **原版扫题输出**：原生答案页 `scanResultNew.js.bin` 继续使用；桥接只保证转发/公式转换。MiniApp 侧才使用自研渲染。两处互不影响。
- **密钥与隐私**：Key 只存设备 config.json（0600）；历史、图片、用量、提示词均在设备本机；`bridge.log` 不包含 Key、Cookie 或题目正文；API 响应不回传 Key。不要在报告或提交中放入真实 Key/Cookie。
