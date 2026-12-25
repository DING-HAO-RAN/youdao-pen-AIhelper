# AI学习助手 v2.2 / v2.2.1 排版与体验修复报告

日期：2026-12-25。目标：修复 AI 学习助手中问答换行异常、Markdown/公式渲染不稳定、字体格式不贴近原生、增加回答全屏查看、修复答疑记录删除键，并把历史保留上限提升到 500 条。

## 1. 交付物

| 文件 | 说明 |
| --- | --- |
| [ai-assistant-v2.2.1.amr](../apps/ai-model-selector/ai-assistant-v2.2.1.amr) | 92,113 字节，appid `8005262200000001`，覆盖安装保留数据；当前真机版本（含化学式与折行修复）。前版 v2.2.0 为 90,690 字节 |
| [qt-bridge-linux-arm64](../tools/ai-bridge/qt-bridge-linux-arm64) | 7,274,648 字节（SHA-256 `AF89F7192ECFE6DF312516B47B1EAD2BD4BDF360370F8433C3755E3D16C16A4A`），Go 静态编译 aarch64，版本 v4.1；已替换并在设备运行 |
| [selector-app](../tools/ai-bridge/selector-app) | 源码：重写 `src/utils/markdown.js` 的 Markdown 部分；新增 `src/utils/textwrap.js`；更新 `RichBlock.vue`、`InlineRun.vue`、`MathNode.vue`、`index.vue`、`SettingsView.vue`、`theme.js`、`package.json`（2.2.0） |
| [render.test.js](../tools/ai-bridge/selector-app/tests/render.test.js) | Node 内置模块的离线回归测试，39 项 |
| [桥接说明](../tools/ai-bridge/README.md) / [使用说明](../docs/使用说明.md) | 已更新当前功能、上限、字体与部署边界 |

## 2. 根因与修复

### 2.1 换行与公式块

- **段落内换行丢失**：旧 `pushText` 把 `\r\n\t` 全部替换为空格，段内每个物理行被合并。现在 `parseInline` 遇到换行输出 `br` 节点，`RichBlock` 按 `br` 拆成多个 `.rb-line` 行容器，每个物理行独立渲染；粗体、行内公式等行内状态仍可跨行延续。
- **行中/半行公式后内容跟在同一行**：旧解析只把行首的 `$$` 当块级公式；夹在文字中的 `$$...$$`、`\[...\]` 被塞进段落的行内流，后续文字与公式共处一个 `flex-wrap`。现在 `extractDisplayFormulas` 在代码围栏之外先把所有 `$$...$$` 与 `\[...\]` 抽成占位行（单行、跨行、行中、同行闭合后还有文字都支持），再按行解析为独立 `formula` 块，公式前后文字各自成段；未闭合的标记保持原文本，不再吞掉后文。代码块与行内代码内的 `$$` 不抽取。
- **Markdown 文本渲染异常**：旧版按固定 42 字切片，在默认 150% 及 180% 缩放下片段宽度超过容器（内容区约 430/323 逻辑 px，42×15px=630px），会溢出或换行错位；同时 `*` 乘号被当斜体、`a<b 且 c>d` 被当 HTML 标签删除、`&lt;b&gt;` 先解码后被当标签剥掉。现在新增 `src/utils/textwrap.js`，按当前缩放下的容器宽度逐字估算折行（非 ASCII 按全角 1em、留 4% 余量），英文尽量整词、中文标点避头尾；`parseInline` 只在存在闭合标记且符合边界时开启强调，标签只剥白名单 ASCII 属性标签，先剥标签再解码实体。
- 列表项未缩进的懒续行归入同一列表项；表格行合并为一个多行段落；`<br>` 转为真实换行。

### 2.2 原生字体与格式

- 回答区文本统一使用系统 `OPPOSans`（原生「扫题解析」答案页的 `message-text` 字体），字号/行高：正文 13.5px/18px，h1 15.5px/20px，h2 14.5px/19px，h3 14px/18.5px，h4 13.5px/18px，行内代码 12.5px/17px。默认 150% 缩放下正文约 20.25px/27px，贴近原生 20px/26px；标题不再大幅放大，仅略增并加粗。
- 公式节点字号同步收紧（普通 13.5px、上下标 9.5px、根号 16px、矩阵括号 26px 等），颜色与主题沿用原有 `light` 判定；`InlineRun.textStyle` 改用实际 `theme` 调色板（旧版只按 light 选 white/green，黑、蓝主题的正文/代码颜色未精确匹配），并修正标题文本的 `irHeading` 样式判定。
- 段间距、列表间距、公式块内边距同步减小；公式块仍保留水平 `scroller`。

### 2.3 全屏查看回答

- 会话页每条 AI 回答头部增加「全屏」按钮（`ma-full`，逻辑高 20px），打开覆盖整个应用的 `.full-overlay`（`position:absolute`、z-index 75），包含「‹ 退出全屏」、标题（全屏查看 · 回答类型）、模型与状态、纵向 `scroller`。
- 全屏复用 `RichBlock` 与 `blocksFor` 渲染，传入更宽的 `fullTextWidth`（`pageWidth - 56`）；生成中显示 `streamLines`，完成后自动切换为排版结果；版本切换、主题切换实时反映；退出/切页/打开其他会话会清空全屏状态。新增主题键 `maFull/maFullText/fullOverlay/fullHead/fullClose/fullCloseText/fullTitle/fullMeta`，四套主题均可读。

### 2.4 答疑记录删除键

- 旧按钮 34×24px，且使用 `@click.stop`；Falcon 的 Vue 2 模板编译器把 `.stop` 编译成 `$event.stopPropagation()`，而 Falcon 原生事件对象不提供该方法，回调在调用 `confirmDelete` 之前抛错，表现为点击无反应。
- 现在删除按钮改为 54×34px（默认 150% 约 81×51px），字号 12px、加粗、圆角 8px；记录卡片拆成「`.hist-open` 打开区域」与「`.hist-del` 删除按钮」两个兄弟节点，删除不再冒泡到打开记录，同时移除所有 `.stop` 修饰符（确认弹层不再点遮罩关闭，只能点取消/确认）。
- 列表每次加载 100 条，底部「加载更多」每次追加 100 条直到 500 条；搜索/排序变化重置为 100 条。

### 2.5 历史上限 500

- `store.go`：`defaultHistoryLimit=500`、`maxHistoryLimit=500`；`AppSettings` 新增 `schema`，旧版没有 `schema` 且 `history_limit==100` 的设置一次性迁移为 500，其他自定义值保留；新 schema 下 100 是用户主动选择，不再迁移。
- `api.go`：`POST /api/settings` 接受 1–500，超出返回 400，错误文案动态使用上限；`main.go` 版本改为 `4.1`。
- `SettingsView.vue`：上限从接口 `max_history_limit` 读取（默认 500）；± 按钮每次 10 条；点击当前数字调起系统键盘直接输入 1–500 的整数（校验整数并保存）；版本行显示 2.2 与桥接 4.1。
- `index.vue`：历史默认上限 500；请求列表按当前 `hShown` 条数（初始 100，加载更多 +100，最大 500）。

## 3. 验证

- `go test ./...`：通过（含新增 `TestHistoryLimitDefaultsAndLegacyMigration`、`TestHistoryLimitSettingsAPI`）。
- `node tools/ai-bridge/selector-app/tests/render.test.js`：34 项通过，覆盖段落换行、行中/跨行/同行闭合 `$$`、`\[`、未闭合不吞后文、列表续行、公式与标签边界、代码块、行内公式、表格、引用、430/323/754/576px 下中文折行不溢出且不丢字、标点不在行首、英文不拆词、超长单词强制拆，以及 `\geqslant`/`\leqslant`/`\hline` 等常见变体命令不露出命令名。
- 构建：staging 复制 `selector-app` 与 `falcon-ui` 到 `<build-staging>`，`aiot-vue-cli build -c -q -p` 成功，归档 `ai-assistant-v2.2.0.amr`（首次构建 89,965 字节；补 LaTeX 变体命令后的最终包为 90,690 字节，见 3.1）；构建字节码中已确认 `OPPOSans`、`font-family`、`ma-full`、`full-overlay`、`hist-more`、`maxLimit` 及 UTF-16 的「全屏查看」「删除」等字符串。
- 桥接二进制：`CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags '-s -w'` 成功，确认包含新校验文案与 4.1。
- 真机安装后再次构建：实机检查旧版用户会话时发现 `\geqslant`、`\leqslant` 被显示成命令名，已在 `SYMBOLS` 补齐 `geqslant/leqslant/gt/lt/implies/iff/colon/complement/lvert/rvert/lVert/rVert/odot/setminus/hookrightarrow/Longrightarrow/...` 等常见命令，`parseCommand` 忽略 `hline/hdashline/cline/mathstrut/strut/relax`、支持 `underbrace/overbrace/substack/fbox/xrightarrow/xleftarrow`，`FUNCTIONS` 补充 `coth/sech/csch/arccot/arcsec/arccsc`；重建后 AMR 为 **90,690 字节**，内含 `app.js.bin` 143,200 字节（md5 `4656acbbc9c68e01c12769267b6524b3`）、`libs/libjsapi_fs.so` 81,552 字节（md5 `30b842d79bf522b5ee42b19120eb249d`），manifest 的 size/md5 与文件名一致。该包已覆盖安装到设备并重启运行时验证。

### 3.1 真机验证（2026-12-25，词典笔 960×266）

- **部署**：AMR 覆盖安装到词典笔（`miniapp_cli install` 返回 `ret:0`），桥接二进制替换为新 v4.1（`/api/status` 返回 `version:4.1`），两次重建后均重启 `/usr/bin/miniapp` 验证新字节码生效。
- **换行与 Markdown（原有记录）**：打开用户原有含题目/答案/解题思路/详细解析的数学会话，实机可见标题加粗、行内公式与文字同排；独立公式块后的「因为」「移项得」「即」「因此」「时，等号成立」「所以」等文字均另起一行，不再接在半行公式块后面。补丁前实机看到的 `x,ygeqslant0`、`geqslant3∛…` 在重建安装后确认显示为「因为 x,y≥0，所以由基本不等式得」与多行 aligned 公式中的 `≥`；`≤` 亦正常显示。
- **真实文字提问与追问**：用当前配置的 `gpt-6.3-astra` 发起一条纯文字提问（要求输出 `##` 标题、两行短句、独立 `$$x^2-1=(x-1)(x+1)$$`、公式后说明和两条列表），再发起一次追问（两行短句 + 行内公式 `$a^2+b^2=c^2$`）。实机确认：标题「测试小结」加粗；「第一句换行测试。」与「第二句换行测试。」各自成行；公式块独立；「公式后的说明文字。」另起一行；两条列表各自成行并带圆点缩进；追问回答的两行分列、「由 a²+b²=c² 可得结论。」行内公式与文字同排、头部显示「追问解答」。测试会话随后通过界面删除，测试用量随原始备份恢复而撤回。
- **字体与密度**：回答正文以系统 OPPOSans 渲染，黑配色下字色与加粗层级正常；标题略大于正文而非大幅放大；段间距、列表间距比旧版紧凑，接近原生答案页观感。
- **全屏查看**：点回答头部的「全屏」打开覆盖层，显示「‹ 退出全屏｜全屏查看 · AI 解答｜gpt-6.3-astra · 完成」，正文换为更宽的行宽，纵向滑动可滚动；点「退出全屏」返回原会话，退出前后会话截图字节一致。
- **删除键与上限**：「答疑记录」页顶部显示「共 36 条 · 最多保留 500 条（可在设置调整）」；删除按钮明显加大（默认缩放约 81×51 屏幕像素）。点击测试记录的「删除」弹出确认层（取消返回、不删任何记录）；点「确认删除」后列表由 37 回到 36、接口 `sessions:36`，底部提示「已删除该记录，用量统计不受影响」。设置页实机显示「答疑记录保留条数：最多保留最近 500 条 · 当前共 36 条（上限 500，点数字可直接输入）」，点数字 500 弹出系统数字键盘并预填 500；`/api/settings` 返回 `history_limit:500,max_history_limit:500`。旧 `settings.json`（100、无 schema）经新桥接迁移后，由 `POST /api/settings` 持久化为 `{"schema":1,"history_limit":500,"user_requirements":""}`。
- **缩放**：全程保留用户原偏好 black/1.4（140%）；另临时切到 180% 重启应用，确认首页、历史页与会话页正常显示，标题加粗、公式块与正文均在内容区内、可纵向滚动；随后恢复 black/1.4 并重启，最终界面正常。
- **收尾**：停止应用与桥接，用测试前备份恢复原始 `data/`（用户原有 36 条历史与原始用量统计），桥接重新拉起后以新版本运行，并将上限 500 持久化；`ui.json` 保持 `{"theme":"black","zoom":1.4}`。设备 `/tmp` 下本次临时文件已删除，`/tmp/.adb_auth_verified` 已撤销（`adb shell id` 回到 `login with "adb shell auth" to continue.`）。用户原有记录未删除、未改写。

## 4. 验证边界与未做项

- **未逐一真机重测的缩放档**：本轮新折行在真机验证了用户原 140% 与临时 180%；离线测试覆盖 100%/150%/180% 对应的容器宽度（576/430/323 逻辑 px 等）。160%/170% 的真机观感未单独复测；上一版 v2.1 的真机缩放验证仅证明旧版基础布局，不等同于 v2.2 全部档位的实机结论。
- **500 条满载性能未实测**：真机只有 36 条用户记录，本轮验证的是上限于接口/文件持久化、设置展示与输入入口，以及列表 37→36 的删除流程；没有在设备上堆到 500 条测滚动/搜索性能，也没有实际把上限改成其他值保存（避免污染用户偏好）。
- **180% 下底部快捷指令行**：回答区与历史页正常，但会话底部的横向快捷按钮（「生成变式」）在 960×266 的 180% 下被右边缘裁切；这是既有底部横排布局在最大缩放下的表现，本轮未改动该区域。默认/原 140% 无此问题。
- 宽度折行为估算（非 ASCII 一律按全角 1em，留 4% 余量）；若实际字体字宽偏差较大，可能在极端符号/窄屏下出现提前换行或行尾留白，需后续按真机截图微调系数。
- 部署需同时更新两端：`ai-assistant-v2.2.0.amr` 覆盖安装（保留数据）与 `/userdisk/p5lab/ai-bridge/qt-bridge` 替换（旧进程先停、新文件 `chmod 700`、再启动），随后重启 `/usr/bin/miniapp` 运行时并打开应用。只装 AMR 不换桥接时上限仍受旧后端 100 限制。
- `qtbridge.exe` 为 Windows 侧旧构建，本轮未重新编译；不影响设备部署（设备使用 `qt-bridge-linux-arm64`）。
- 未修改原生「扫题解析」答案页 `scanResultNew.js.bin`；本轮只改 AI 学习助手 MiniApp 与桥接。真机验证仅覆盖 OpenAI 兼容渠道的 `gpt-6.3-astra` 纯文字提问/追问；其他协议与带图/作文路径仍以既有单测与上一版验证为边界。

## 5. 任务期文件

- `work/ai-assistant-v2.2/`：按约定保留任务期的解析器/折行脚本（`markdown-tail.js`、`test-markdown.js`、`test-textwrap.js`）、Web 预览构建日志（`web-build.log`）、任务说明（`README.md`）与临时解锁脚本副本（`unlock_for_device.py`，仅脚本、不含设备数据），不属于交付物。
- 收尾已删除：全部真机截图（`shots/`）、含原始用户数据的备份（`device-backup/`）、AMR 解包检查目录、临时请求/分析脚本与 `tools-tmp/`、`mtp_check.py`；构建 staging `<build-staging>` 已删除。最终仓库与设备 `/tmp` 不留验证截图或测试会话。

## 6. v2.2.1 修订：化学式与加粗末字裁切（2026-12-25）

真机复查原有化学题会话时发现两类残留问题，已一并修复并覆盖安装：

1. **化学公式无法正常渲染**：`\mathrm{...}`、`\text{...}`、`\mathbf{...}` 等文本命令原先直接用 `readRawGroup()` 取原文，不解析内部的 `^`、`_` 与命令，导致 `\mathrm{Cr_2O_7^{2-}}`、`\mathrm{C\equiv O}`、`\mathrm{1s^22s^22p^2}`、`\mathrm{mol\cdot L^{-1}}` 全部露出原始 TeX 标记；`\rightleftharpoons`、`\multicolumn`、`\ce{...}` 也未支持。现改为 `parseArg()` + `applyStyle()` 递归保留上下标/分式/根号结构并统一设正体；补齐 `⇌`、`⇋`、`⟷`、`\xrightleftharpoons`、`\xlongequal` 等反应符号；`\multicolumn`/`\multirow` 只取内容参数；`\ce{...}` 实现数字下标、隐式/显式电荷与反应箭头条件转换。对用户历史中 821 条公式做全量离线回归，无命令名与 TeX 标记残留。
2. **加粗/正文末字被吞掉一半**：实测 Falcon 的 OPPOSans 全角字渲染宽约为 CSS 字号的 1.13 倍，而 `textwrap.js` 按 1em 估算，行尾最后一字超出容器被裁掉半边，粗体更明显。现将全角字宽估算改为 `fs * 1.13`，粗体/标题再放宽 8% 并把行宽上限收紧到 0.90（`InlineRun.vue` 粗体/标题另加 `padding-right: 2px`）；标点避头尾吸收上限同步调整。

验证：`render.test.js` 由 34 项增至 39 项（新增 `mathrm` 上下标与键线、化学平衡与反应条件、`array` 中 `multicolumn`/`phantom`、`ce` 下标与电荷、粗体折行保守度），全部通过；`go test -count=1 ./...` 通过；构建 `ai-assistant-v2.2.1.amr`（92,113 字节）覆盖安装并重启运行时。真机确认 `2CrO₄²⁻+2H⁺⇌Cr₂O₇²⁻+H₂O`、`1s²2s²2p²`、`C≡O`、`O→C` 与加粗段落末字均完整显示、无裁切。用户原有 28 条历史、原始用量与 black/1.4 偏好未改动，设备临时 root 标记已撤销。
