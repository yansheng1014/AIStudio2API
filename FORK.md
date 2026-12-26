# AIStudio2API —— 个人增强分支（v0.4.2-uncut.3）

本仓库是 [Mag1cFall/AIStudio2API](https://github.com/Mag1cFall/AIStudio2API) 的个人增强分支，基于上游 **v0.4.2** 构建，集成了 `-uncut` 抗截断低延迟流式包装、多轮思考链稳定保障、多模态文件上传支持、思考强度映射修复、智能内存治理、`WAA_HEAP_MB` 堆上限、移动端控制台布局修复与 Linux ARM64 静态构建工作流。

本仓库不包含任何账号、Cookie、API Key、服务器地址、域名、代理节点或密钥。

## 核心增强特性

### 1. `-uncut` 抗截断与低延迟分段流式（[docs/uncut.md](docs/uncut.md)）

把对话整体改写成单工具调用链，让模型将完整正文写入 `emit_complete_response(display_stream, more)`，服务端实时解包还原为标准正文流。

- **模型触发与思考后缀**：
  - 自动为所有支持函数调用的对话模型暴露 `-uncut` 别名（兼容 `防外审截断-` 前缀），如 `gemini-3.1-pro-preview-uncut`、`gemini-3.8-flash-uncut`。
  - 同时支持 `model-uncut(effort)` 与 `model(effort)-uncut` 两种思考强度后缀写法（如 `gemini-3.1-pro-preview-uncut(high)`、`gemini-3.1-pro-preview(high)-uncut`）。
  - 完整支持与上游 `MODEL_GROUPS` 模型组协同：既可在组内配置 `-uncut` 成员，也可对组名直接加 `-uncut` 调用。
  - 四协议自动生效：OpenAI Chat / Responses、Anthropic Messages、Gemini `generateContent` / `streamGenerateContent` / `countTokens`。
- **低延迟分段流式与自动续接**：
  - 指令引导模型在单回合内将回复拆分为多个短小并行调用（约 `60–120` 字 / `1–2` 句话），每收到一个 `emit_complete_response` 立即原样下发 `EventText`，不再等到整篇结束。
  - 若模型在某块设 `more=true` 提前结束回合，服务端自动回传 `functionResponse` 无感续接（最多 8 轮）；续接轮独立跟踪工具/纯文本状态，偶发退化为纯文本时也不会丢失后半段正文。
  - 对最近 3 轮较长的历史 `assistant` 回复自动按句/段均匀拆块为并行调用示范（最多 40 块，超长文本动态均匀放大块长），彻底解决长对话退化回单次整篇输出或尾块卡顿的问题。
  - 若模型偶发退化为直接输出纯文本（`fallback=true`），超过 120 字节即提前切换实时流式放行，不再死等 `EventFinish` 一次性刷屏。
- **多轮思考链稳定与严格先思考后输出**：
  - 为最近 3 轮历史 `assistant` 的工具调用前保留（截断至 300 字）或补入简洁 `Thought` 块（显式关闭思考 `none`/`budget=0` 时不注入），防止 Gemini 3.x 在连续无思考工具链中跳过思考阶段。
  - 正文一旦开始输出，后续（含自动续接轮）偶发的 `EventReasoning` 仅对客户端隐藏而不关闭上游续接思考，兼顾续写质量与前端单思考框体验。
- **支持文件与多模态附件上传**：
  - 支持在 `-uncut` 对话的用户轮上传图片、PDF、文档、音频与视频附件（随同轮 `functionResponse` 一并送往上游）。
- **稳定性保护**：
  - 禁用 `-uncut` 下的 `turn_store` 历史令牌恢复，避免同对话从普通模型切到 `-uncut` 时混入旧 `turnToken` 或因历史 `Thought` 块报错。
  - 修复已输出正文的 `-uncut` 请求在遇到尾帧中断/策略终态时的优雅收尾逻辑。
  - 包装模式下自动隐藏客户端工具、关闭上游 reply tool；日志 `uncut 包装完成` 输出 `tool_calls / tool_chars / continuations / plain_chars / fallback / output_tokens / thinking_tokens / finish_reason`。

核心实现：`internal/aistudio/anticensor.go`、`internal/aistudio/anticensor_test.go`、`internal/api/anticensor.go` 及 `generate.go` / `service.go` / `runtime.go` 集成。

### 2. 思考强度映射与移动端 UI 修复

- 修复仅支持 `ThinkingBudget`（不支持 `ThinkingLevel`）的模型（如 Gemini 2.5 系列及其 `-uncut` 别名）设置 `reasoning_effort` 时仅处理 `none`、忽略 `minimal / low / medium / high / xhigh / max` 的缺陷，统一映射为对应 token 预算（`0 / 512 / 1024 / 8192 / 16384 / 24576`）。
- 修复 Web 控制台移动端导航与设置面板 `.sr-only` 状态圆点逃逸导致视口横向撑宽的问题（`web/src/App.vue`、`web/src/components/SettingsPanel.vue`）。

### 3. 智能清理与低内存治理（[docs/smart-cleanup.md](docs/smart-cleanup.md)）

- 支持 `WAA_HEAP_MB` 环境变量限制 SpiderMonkey 引擎最大堆内存，适配低内存设备。
- Go 堆超阈值：`runtime.GC + debug.FreeOSMemory`（毫秒级回收）。
- 服务 cgroup 内存超 `CLEANUP_MEMORY_HIGH_MB` 且 Worker 空闲：关闭空闲常驻 Worker 释放浏览器进程内存（下次请求自动冷启动）。
- 达到 `CLEANUP_MEMORY_CRITICAL_MB`：同样执行回收并输出 `WARN` 日志。
- 安全约束：仅在空闲 ≥ `CLEANUP_IDLE_SECONDS` 且无活动请求/租约时触发，两次动作最小间隔 `CLEANUP_ACTION_GAP_SECONDS`。

配置（从进程环境变量或工作目录 `.env` 读取）：

```ini
CLEANUP_ENABLED=true
CLEANUP_INTERVAL_SECONDS=60
CLEANUP_MEMORY_HIGH_MB=1536
CLEANUP_MEMORY_CRITICAL_MB=2560
CLEANUP_IDLE_SECONDS=900
CLEANUP_ACTION_GAP_SECONDS=600
CLEANUP_GO_HEAP_MB=128
```

### 4. 上游 v0.4.2 基线能力

- **模型组与额度预估**：支持 `MODEL_GROUPS` 同账号降级与用量页按「账号 × 模型」额度/耗尽时间预估
- **自定义 Camoufox 与 Live 长会话**：支持 `CAMOUFOX_PATH` / `CAMOUFOX_VERSION`、搜索额度独立冷却与 Live 自动续接
- **200 MiB 无 Drive 内联附件**（#420）：没有 Drive 授权的账户可直接内联发送 200 MiB 以内附件，与 `-uncut` 用户轮附件上传无缝配合
- **零闲置常驻资源开销**：闲置账户常驻协程与统计定时器归零，SpiderMonkey 闲置取统计不再唤醒引擎，修复 Linux CLI 打开管理页遗留僵尸进程
- **流式与管理端大幅提速**：OpenAI 流式写出中位耗时 `7.7ms → 1.68ms`、日志分组与请求深翻页毫秒级响应
- **404 自动刷新模型目录**、多账户共用浏览器与引擎、Nano Banana 3、TTS、音频转录与 Live Interactions
- 依赖基线：Go `1.27.4`、SpiderMonkey `v159.0-aistudio2api.7`、libwebp `v1.6.0-aistudio2api.1`

## 构建方式

### 方式一：GitHub Actions（推荐，Linux ARM64 静态二进制）

仓库内置 [`.github/workflows/build-arm64.yml`](.github/workflows/build-arm64.yml)，可在 Actions 页面手动触发 `Build Linux ARM64`（`workflow_dispatch`），自动构建静态链接的 `aistudio2api` 与单元测试二进制 `aistudio.test`。

### 方式二：本地源码构建

```bash
export SPIDERMONKEY_DIR=/path/to/spidermonkey-v159.0-aistudio2api.7
export LIBWEBP_DIR=/path/to/libwebp-v1.6.0-aistudio2api.1
export CGO_CPPFLAGS="-I$SPIDERMONKEY_DIR/include -I$LIBWEBP_DIR/include"
export CGO_CXXFLAGS="$CGO_CPPFLAGS"
export CGO_LDFLAGS="-L$SPIDERMONKEY_DIR/lib -L$LIBWEBP_DIR/lib"
npm ci --prefix web && npm run build --prefix web
go build -trimpath -ldflags "-X github.com/Mag1cFall/AIStudio2API/internal/app.version=v0.4.2-uncut.3" -o aistudio2api ./cmd/aistudio2api
```

Linux 使用 Zig 构建静态二进制可参考 `README.md` 或 `.github/workflows/build-arm64.yml`。

## 相关文档

- [CHANGELOG-fork.md](CHANGELOG-fork.md)：分支完整更新记录
- [docs/uncut.md](docs/uncut.md)：`-uncut` 抗截断与分段流式详细说明
- [docs/smart-cleanup.md](docs/smart-cleanup.md)：智能内存清理策略与调参建议
- [docs/debugging.md](docs/debugging.md)：构建、思考档位与排障笔记
