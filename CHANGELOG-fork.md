# Fork 变更记录

## v0.4.2-uncut.3（2026-12-26）

- **锁定 `-uncut`「先思考、后输出」并修复续接轮状态机 Bug**：
  - 正文一旦开始输出，后续（含 `more=true` 自动续接轮）偶发的 `EventReasoning` 仅对客户端隐藏，不关闭上游续接轮的内部思考，兼顾续写质量与前端单思考框体验。
  - 拆分 `emittedTool` / `roundEmittedTool` / `emittedContent`，修复自动续接轮若模型偶发退化为纯文本输出时被首轮 `emittedTool=true` 静默吞掉后半段正文的严重 Bug。

## v0.4.2-uncut.2（2026-12-26）

- **修复 `-uncut` 多轮对话思考链缺失问题**：
  - 为最近 3 轮历史 `assistant` 工具调用前保留（截断至 300 字符）或补入简洁 `Thought` part（当显式指定 `reasoning_effort=none` 或 `thinking_budget=0` 时不注入），打破 Gemini 3.x 在连续无思考工具调用链中跳过思考阶段的上下文惯性。
  - 调整 `antiCensorDirective` 与 `antiCensorReminder`，明确先正常进行内部思考再通过 `emit_complete_response` 并行分段输出。
  - 端到端实测 `gemini-3.8-flash-uncut`（low/medium/high）、`gemini-3.1-pro-preview-uncut(medium)` 与 `gemini-helium-uncut(medium)` 多轮思考链与分段流式均恢复稳定。

## v0.4.2-uncut.1（2026-12-26）

- **基线升级至上游 `v0.4.2`**：
  - 支持模型组（`MODEL_GROUPS`）按优先级同账号先降级再换号、用量页按「账号 × 模型」预估每日剩余额度与耗尽时间、自定义 Camoufox 来源（`CAMOUFOX_PATH` / `CAMOUFOX_VERSION`）、Google 搜索额度独立冷却、Live 长会话自动续接、`gemini-helium` 计费、函数名自动兼容改写及新账号条款/验证状态自动核验。
- **`-uncut` 与模型组协同支持**：支持模型组名加 `-uncut` 或组内成员带 `-uncut`，`CountTokens` 与 `Generate` 均正确剥离后缀并传递 `AntiCensor`。
- **手机端控制台布局修复**：为 [App.vue](web/src/App.vue) 与 [SettingsPanel.vue](web/src/components/SettingsPanel.vue) 中包含 `.sr-only` 的状态圆点补充 `relative`，修复移动端横向视口撑宽与内容挤压在左半屏的问题。
- 完整保留 `WAA_HEAP_MB` SpiderMonkey 堆上限配置、`-uncut` 抗截断分段流式、文件上传、预算型思考强度映射与智能内存清理能力。

## v0.4.1-uncut.1（2026-12-19）

- **基线升级至上游 `v0.4.1`**：
  - 无 Drive 授权账户支持 200 MiB 以内内联附件发送（#420），与 `-uncut` 文件上传完美配合。
  - 闲置账户常驻协程与统计定时器归零，SpiderMonkey 闲置取统计不再唤醒引擎，修复 Linux CLI 打开管理页遗留僵尸进程（#419）。
  - OpenAI 流式写出、管理端日志分组与请求记录深翻页显著提速；上游 404 自动刷新模型目录（#408/#414）。
- 完整保留 `v0.4.0-uncut.4` 的全部 `-uncut` 抗截断分段流式、文件上传、预算型思考强度映射与智能内存清理能力。

## v0.4.0-uncut.4（2026-12-19）

- **新增 `-uncut` 文件与多模态附件上传支持**：放开用户轮 `InlineData / File / Upload / ExternalMedia` 限制，随同轮 `functionResponse` 一并发送；修正 `antiCensorWithReminder` 定位最后一个 `FunctionResult` 追加提醒。
- **修复预算型模型思考强度失效**：为仅支持 `ThinkingBudget`（不支持 `ThinkingLevel`）的模型映射完整 `reasoning_effort` 档位（`none / minimal / low / medium / high / xhigh / max`）。
- **修复模型后缀顺序与 `CountTokens`**：`ResolveAntiCensorModel` 同时支持 `model-uncut(effort)` 与 `model(effort)-uncut`；`Generate` 与 `CountTokens` 统一先剥离 `-uncut` 再解析思考后缀。
- **消除长对话尾块卡顿与 fallback 整篇憋字**：历史拆块上限提升至 `40` 并对超长回复动态均匀放大块长；纯文本 fallback 超过 `120` 字节时提前流式放行。
- **修复状态串扰与尾帧异常恢复**：`-uncut` 禁用 `turn_store` 历史恢复并宽容跳过历史 `Thought`；修复 `calledFunction` 误判导致的尾帧异常报错；`antiCensorTools()` 保留 `ToolConfig`。
- 补充完整单元测试并设为仓库 `main` 默认分支。

## v0.4.0-uncut.3（2026-12-19）

- 将 `-uncut` 单块流式粒度由 `200–500` 字缩小至 `~60–120` 字（1–2 句话），取消块间强制插入 `\n\n`，改为原样拼接。
- 新增最近 3 轮历史 `assistant` 回复自动并行拆块示范（配对等量 `functionResponse`），防止多轮对话退化回单次整篇调用。

## v0.4.0-uncut.2（2026-12-19）

- 实现 `-uncut` 并行分段实时流式吐字与 `more=true` 自动续接（最多 8 轮），兼容 `default_api:` 前缀及 `more` 参数多种格式容错。
- `.github/workflows/build-arm64.yml` 同步构建 `aistudio.test` 用于 ARM64 本机全量单测。

## v0.4.0-uncut.1（2026-12-19）

- 基线升级：上游 `v0.3.15` → `v0.4.0`（多账户共用浏览器与引擎、Nano Banana 3、转录模型等）。
- 完整迁移并适配 `-uncut` 抗截断与智能内存清理到 v0.4.0 架构。
- 构建依赖升级：Go `1.27.4`、SpiderMonkey `v159.0-aistudio2api.7`、libwebp `v1.6.0-aistudio2api.1`。

## v0.3.15-uncut.1（2026-11-28）

- 基线升级：上游 v0.3.1 → v0.3.15
- 保留并适配：`-uncut` 抗截断、智能清理
- 新增：`docs/uncut.md`、`docs/smart-cleanup.md`、`docs/debugging.md`、`scripts/build-linux.sh`

## v0.3.1-uncut.5

- 初版抗截断与智能清理（基于 v0.3.1）
