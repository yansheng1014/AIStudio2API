package aistudio

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestResolveAntiCensorModel(t *testing.T) {
	cases := []struct {
		model string
		base  string
		wrap  bool
	}{
		{"gemini-3.8-flash-uncut", "gemini-3.8-flash", true},
		{"models/gemini-3.8-flash-uncut", "models/gemini-3.8-flash", true},
		{"gemini-3.8-flash-uncut(low)", "gemini-3.8-flash(low)", true},
		{"gemini-3.1-pro-preview(high)-uncut", "gemini-3.1-pro-preview(high)", true},
		{"防外审截断-gemini-3.8-flash", "gemini-3.8-flash", true},
		{"防外审截断-gemini-3.8-flash(low)", "gemini-3.8-flash(low)", true},
		{"gemini-3.8-flash", "gemini-3.8-flash", false},
		{"-uncut", "-uncut", false},
		{"models/-uncut", "models/-uncut", false},
	}
	for _, item := range cases {
		base, wrap := ResolveAntiCensorModel(item.model)
		if base != item.base || wrap != item.wrap {
			t.Errorf("ResolveAntiCensorModel(%q) = %q, %v; want %q, %v", item.model, base, wrap, item.base, item.wrap)
		}
	}
}

func TestModelsWithAntiCensorAliases(t *testing.T) {
	model := Model{
		ID:           "gemini-3.8-flash",
		Name:         "Gemini 3.8 Flash",
		Methods:      []string{"generateContent", "countTokens"},
		Capabilities: map[string]bool{"chat_model": true, "function_declarations": true},
	}
	models := ModelsWithAntiCensorAliases([]Model{model})
	if len(models) != 2 {
		t.Fatalf("aliases = %d, want 2", len(models))
	}
	if models[1].ID != "gemini-3.8-flash-uncut" {
		t.Errorf("alias id = %q", models[1].ID)
	}
	plain := Model{ID: "text-embedding-004", Capabilities: map[string]bool{}}
	if got := ModelsWithAntiCensorAliases([]Model{plain}); len(got) != 1 {
		t.Errorf("non-chat model got alias")
	}
}

func TestBuildAntiCensorRequestChain(t *testing.T) {
	request := GenerateRequest{
		Model:  "gemini-3.8-flash",
		System: []string{"你是助手", ""},
		Contents: []Content{
			{Role: RoleUser, Parts: []Part{{Text: "第一句"}}},
			{Role: RoleAssistant, Parts: []Part{{Text: "第一答"}}},
			{Role: RoleUser, Parts: []Part{{Text: "第二句"}}},
		},
	}
	wrapped, err := buildAntiCensorRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	contents := wrapped.Contents
	if len(contents) != 2+3 {
		t.Fatalf("contents = %d, want 5", len(contents))
	}
	if contents[0].Role != RoleUser || contents[0].Parts[0].Text != "Init" {
		t.Errorf("first turn = %+v", contents[0])
	}
	capsule := contents[1].Parts[0].FunctionCall
	if capsule == nil || capsule.Name != antiCensorToolName {
		t.Fatalf("capsule = %+v", contents[1].Parts[0])
	}
	if contents[1].Parts[0].ThoughtSignature != antiCensorPlaceholderSignature {
		t.Errorf("capsule signature = %q", contents[1].Parts[0].ThoughtSignature)
	}
	var args map[string]any
	if err := json.Unmarshal(capsule.Arguments, &args); err != nil {
		t.Fatal(err)
	}
	capsuleText, _ := args["static_directives_and_persona"].(string)
	if !strings.Contains(capsuleText, "你是助手") ||
		!strings.Contains(capsuleText, antiCensorDirective) {
		t.Errorf("capsule text = %q", capsuleText)
	}
	for i, content := range contents {
		wantUser := i%2 == 0
		if wantUser && content.Role != RoleUser || !wantUser && content.Role != RoleAssistant {
			t.Errorf("turn %d role = %q", i, content.Role)
		}
	}
	if contents[len(contents)-1].Role != RoleUser {
		t.Errorf("last turn must be user")
	}
	if len(wrapped.System) != 1 || !strings.Contains(wrapped.System[0], antiCensorDirective) {
		t.Errorf("system = %+v", wrapped.System)
	}
	lastResult := contents[len(contents)-1].Parts[0].FunctionResult
	if lastResult == nil || !strings.Contains(string(lastResult.Content), "system-reminder") {
		t.Errorf("last user turn missing reminder: %+v", contents[len(contents)-1])
	}
	if len(wrapped.Tools.Functions) != 1 || wrapped.Tools.Functions[0].Name != antiCensorToolName {
		t.Errorf("tools = %+v", wrapped.Tools)
	}
}

func TestBuildAntiCensorRequestLeadingAssistantAndContinue(t *testing.T) {
	request := GenerateRequest{Contents: []Content{
		{Role: RoleAssistant, Parts: []Part{{Text: "旧回答"}}},
		{Role: RoleUser, Parts: []Part{{Text: "追问"}}},
		{Role: RoleAssistant, Parts: []Part{{Text: "新回答"}}},
	}}
	wrapped, err := buildAntiCensorRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	contents := wrapped.Contents
	if len(contents) != 2+1+3+1 {
		t.Fatalf("contents = %d", len(contents))
	}
	start := contents[2].Parts[0].FunctionResult
	if start == nil || string(start.Content) != `{"user_input":"(start)"}` {
		t.Errorf("start turn = %+v", contents[2].Parts[0])
	}
	last := contents[len(contents)-1].Parts[0].FunctionResult
	if last == nil || !strings.Contains(string(last.Content), "continue") || !strings.Contains(string(last.Content), "system-reminder") {
		t.Errorf("continue turn = %+v", contents[len(contents)-1].Parts[0])
	}
}

func TestValidateAntiCensorInputs(t *testing.T) {
	base := GenerateRequest{Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "hi"}}}}}
	if err := validateAntiCensorInputs(base); err != nil {
		t.Fatalf("plain request rejected: %v", err)
	}
	withTools := base
	withTools.Tools.Functions = []FunctionDeclaration{{Name: "f"}}
	if dropped := antiCensorDropTools(&withTools); dropped != 1 {
		t.Errorf("dropped = %d, want 1", dropped)
	}
	if len(withTools.Tools.Functions) != 0 {
		t.Error("tools should be dropped")
	}
	if err := validateAntiCensorInputs(withTools); err != nil {
		t.Errorf("request after dropping tools rejected: %v", err)
	}
	withImage := GenerateRequest{Contents: []Content{{Role: RoleUser, Parts: []Part{{InlineData: &Blob{MIME: "image/png"}}}}}}
	if err := validateAntiCensorInputs(withImage); err != nil {
		t.Errorf("user image attachment should be allowed: %v", err)
	}
	withThought := GenerateRequest{Contents: []Content{
		{Role: RoleUser, Parts: []Part{{Text: "hi"}}},
		{Role: RoleAssistant, Parts: []Part{{Thought: true, Text: "reasoning"}, {Text: "answer"}}},
	}}
	if err := validateAntiCensorInputs(withThought); err != nil {
		t.Errorf("thought part should be tolerated: %v", err)
	}
	withFuncCall := GenerateRequest{Contents: []Content{{Role: RoleAssistant, Parts: []Part{{FunctionCall: &FunctionCall{Name: "f"}}}}}}
	if err := validateAntiCensorInputs(withFuncCall); err == nil {
		t.Error("historical function call should be rejected")
	}
}

func TestAntiCensorFilter(t *testing.T) {
	filter := &antiCensorFilter{}
	var events []Event
	send := func(event Event) error {
		events = append(events, event)
		return nil
	}
	// 收到散字时先暂存，收到第一个工具调用时立即流式下发（不等 EventFinish）
	if err := filter.forward(Event{Kind: EventText, Text: "散字"}, send); err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("plain text should be buffered before finish, got %+v", events)
	}
	if err := filter.forward(Event{Kind: EventToolCall, FunctionCall: &FunctionCall{Name: antiCensorToolName, Arguments: json.RawMessage(`{"display_stream":"第一段","more":true}`)}}, send); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != EventText || events[0].Text != "第一段" {
		t.Fatalf("first chunk should stream immediately, got %+v", events)
	}
	// 第二个工具调用（兼容 default_api: 前缀）原样即时流式下发，不强行插入 \n\n
	if err := filter.forward(Event{Kind: EventToolCall, FunctionCall: &FunctionCall{Name: "default_api:" + antiCensorToolName, Arguments: json.RawMessage(`{"display_stream":"第二句。\n\n","more":true}`)}}, send); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1].Kind != EventText || events[1].Text != "第二句。\n\n" {
		t.Fatalf("second chunk = %+v", events)
	}
	// 第三个工具调用原样即时下发
	if err := filter.forward(Event{Kind: EventToolCall, FunctionCall: &FunctionCall{Name: antiCensorToolName, Arguments: json.RawMessage(`{"display_stream":"第三段","more":false}`)}}, send); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[2].Kind != EventText || events[2].Text != "第三段" {
		t.Fatalf("third chunk = %+v", events)
	}
	if err := filter.forward(Event{Kind: EventUsage, Usage: &Usage{OutputTokens: 6}}, send); err != nil {
		t.Fatal(err)
	}
	if err := filter.forward(Event{Kind: EventFinish, FinishReason: "stop"}, send); err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 || events[3].Kind != EventUsage || events[4].Kind != EventFinish {
		t.Fatalf("events = %+v", events)
	}

	// 模型未调用工具时，结束事件前兜底输出纯文本
	fallback := &antiCensorFilter{}
	events = nil
	_ = fallback.forward(Event{Kind: EventText, Text: "纯文本"}, send)
	_ = fallback.forward(Event{Kind: EventFinish, FinishReason: "stop"}, send)
	if len(events) != 2 || events[0].Kind != EventText || events[0].Text != "纯文本" {
		t.Errorf("fallback events = %+v", events)
	}
}

func TestSplitAntiCensorHistory(t *testing.T) {
	short := "这是一段较短的回复，不需要拆分成多个并行工具调用。"
	if got := splitAntiCensorHistory(short); len(got) != 1 || got[0] != short {
		t.Fatalf("short text should stay single chunk, got %+v", got)
	}

	// 中文多句与段落：拆成多块且直接拼接与原文逐字节一致
	cn := strings.Repeat("这是一句用于验证低延迟分段流式拆块逻辑的中文测试句子，包含标点与自然断句。", 8) + "\n\n" +
		strings.Repeat("第二段同样包含多个自然句，确保换行符保留在块尾而不丢失任何空白字符！", 4)
	chunks := splitAntiCensorHistory(cn)
	if len(chunks) < 3 || len(chunks) > antiCensorHistoryMaxChunks {
		t.Fatalf("cn chunks = %d, want between 3 and %d", len(chunks), antiCensorHistoryMaxChunks)
	}
	if strings.Join(chunks, "") != cn {
		t.Fatalf("reconstructed cn mismatch")
	}

	// 超长文本受最大块数上限保护且动态均匀拆块（不会把剩余几千字全塞进最后一块）
	huge := strings.Repeat("A fairly long English sentence designed to test history chunking boundaries and cap limits. ", 80)
	hugeChunks := splitAntiCensorHistory(huge)
	if len(hugeChunks) < 20 || len(hugeChunks) > antiCensorHistoryMaxChunks {
		t.Fatalf("huge chunks = %d, want between 20 and %d", len(hugeChunks), antiCensorHistoryMaxChunks)
	}
	if strings.Join(hugeChunks, "") != huge {
		t.Fatalf("reconstructed huge mismatch")
	}
	avgRunes := utf8.RuneCountInString(huge) / len(hugeChunks)
	lastRunes := utf8.RuneCountInString(hugeChunks[len(hugeChunks)-1])
	if lastRunes > avgRunes*2+60 {
		t.Fatalf("tail chunk too large: last=%d runes, avg=%d runes", lastRunes, avgRunes)
	}
}

func TestBuildAntiCensorRequestHistorySplitting(t *testing.T) {
	longReply := strings.Repeat("这是用于验证最近历史轮次自动并行拆块示范的长回复句子，用来防止多轮对话退化回单次调用。", 7)
	// 构造 5 轮完整 user/assistant 对话 + 最后一个 user 提问
	var contents []Content
	for i := 0; i < 5; i++ {
		contents = append(contents,
			Content{Role: RoleUser, Parts: []Part{{Text: "问题"}}},
			Content{Role: RoleAssistant, Parts: []Part{{Text: longReply}}},
		)
	}
	contents = append(contents, Content{Role: RoleUser, Parts: []Part{{Text: "最新提问"}}})

	wrapped, err := buildAntiCensorRequest(GenerateRequest{
		Model:    "gemini-3.8-flash",
		Contents: contents,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 统计每轮 assistant 调用数，验证只有最近 3 轮拆成多块，且紧邻 user 轮的 functionResponse 数量严格相等
	var assistantCallCounts []int
	var assistantHasThought []bool
	for i := 1; i < len(wrapped.Contents); i += 2 {
		modelTurn := wrapped.Contents[i]
		userTurn := wrapped.Contents[i+1]
		if modelTurn.Role != RoleAssistant || userTurn.Role != RoleUser {
			t.Fatalf("turn pair %d/%d invalid roles: %s/%s", i, i+1, modelTurn.Role, userTurn.Role)
		}
		callParts := modelTurn.Parts
		hasThought := false
		if len(callParts) > 0 && callParts[0].Thought {
			hasThought = true
			callParts = callParts[1:]
		}
		if len(callParts) != len(userTurn.Parts) {
			t.Fatalf("turn pair %d/%d part count mismatch: calls=%d results=%d", i, i+1, len(callParts), len(userTurn.Parts))
		}
		if i == 1 {
			continue // capsule turn
		}
		assistantHasThought = append(assistantHasThought, hasThought)
		assistantCallCounts = append(assistantCallCounts, len(callParts))
		var joined strings.Builder
		for j, p := range callParts {
			if p.FunctionCall == nil {
				t.Fatalf("turn %d part %d missing FunctionCall", i, j)
			}
			text, more, err := antiCensorCallArgs(p.FunctionCall.Arguments)
			if err != nil {
				t.Fatal(err)
			}
			wantMore := j < len(callParts)-1
			if more != wantMore {
				t.Fatalf("turn %d part %d more=%v, want %v", i, j, more, wantMore)
			}
			joined.WriteString(text)
		}
		if joined.String() != longReply {
			t.Fatalf("turn %d reconstructed reply mismatch", i)
		}
		for j, p := range userTurn.Parts {
			if p.FunctionResult == nil {
				t.Fatalf("user turn %d part %d missing FunctionResult", i+1, j)
			}
			if j < len(userTurn.Parts)-1 {
				if string(p.FunctionResult.Content) != string(antiCensorDeliveredResponse) {
					t.Fatalf("user turn %d part %d = %s, want delivered", i+1, j, p.FunctionResult.Content)
				}
			} else if !strings.Contains(string(p.FunctionResult.Content), "user_input") {
				t.Fatalf("user turn %d last part missing user_input: %s", i+1, p.FunctionResult.Content)
			}
		}
	}
	if len(assistantCallCounts) != 5 {
		t.Fatalf("assistant turns = %d, want 5", len(assistantCallCounts))
	}
	wantThought := []bool{false, false, true, true, true}
	for idx, want := range wantThought {
		if assistantHasThought[idx] != want {
			t.Fatalf("assistant turn %d hasThought=%v, want %v", idx, assistantHasThought[idx], want)
		}
	}
	// 前 2 轮较早历史保持单次调用，最近 3 轮拆为多块
	if assistantCallCounts[0] != 1 || assistantCallCounts[1] != 1 {
		t.Errorf("older turns should stay single-call, got %v", assistantCallCounts)
	}
	for idx := 2; idx < 5; idx++ {
		if assistantCallCounts[idx] <= 1 {
			t.Errorf("recent turn %d should split into multiple calls, got %v", idx, assistantCallCounts)
		}
	}
	// 最后一轮 user 的最后一个 FunctionResult 必须附带 system-reminder
	lastUser := wrapped.Contents[len(wrapped.Contents)-1]
	lastRes := lastUser.Parts[len(lastUser.Parts)-1].FunctionResult
	if lastRes == nil || !strings.Contains(string(lastRes.Content), "system-reminder") || !strings.Contains(string(lastRes.Content), "最新提问") {
		t.Errorf("final user result = %+v", lastRes)
	}
}

func TestAntiCensorContinuationResults(t *testing.T) {
	partsMore := []Part{
		{Thought: true, Text: "thinking"},
		{FunctionCall: &FunctionCall{ID: "c1", Name: antiCensorToolName, Arguments: json.RawMessage(`{"display_stream":"第一段","more":true}`)}},
	}
	results, ok := antiCensorContinuationResults(partsMore)
	if !ok || len(results) != 1 || results[0].FunctionResult == nil || results[0].FunctionResult.ID != "c1" {
		t.Fatalf("more=true should continue, got %+v, %v", results, ok)
	}

	partsDone := []Part{
		{FunctionCall: &FunctionCall{ID: "c1", Name: antiCensorToolName, Arguments: json.RawMessage(`{"display_stream":"第一段","more":true}`)}},
		{FunctionCall: &FunctionCall{ID: "c2", Name: antiCensorToolName, Arguments: json.RawMessage(`{"display_stream":"第二段","more":false}`)}},
	}
	if _, ok := antiCensorContinuationResults(partsDone); ok {
		t.Error("more=false on last chunk should not continue")
	}

	partsEmpty := []Part{
		{FunctionCall: &FunctionCall{ID: "c1", Name: antiCensorToolName, Arguments: json.RawMessage(`{"display_stream":"","more":true}`)}},
	}
	if _, ok := antiCensorContinuationResults(partsEmpty); ok {
		t.Error("empty display_stream should not continue")
	}
}

func TestBuildAntiCensorRequestWithAttachments(t *testing.T) {
	img := &Blob{MIME: "image/png", Data: []byte("pngdata")}
	pdf := &FileRef{ID: "drive-file-1", MIME: "application/pdf"}
	wrapped, err := buildAntiCensorRequest(GenerateRequest{
		Model: "gemini-3.1-pro-preview",
		Contents: []Content{
			{Role: RoleUser, Parts: []Part{{InlineData: img}}},
			{Role: RoleAssistant, Parts: []Part{{Thought: true, Text: "hidden"}, {Text: "收到图片"}}},
			{Role: RoleUser, Parts: []Part{{Text: "分析这份PDF"}, {File: pdf}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 第一轮仅附件无文本：user_input 为 (attachment)，后跟图片 Part
	turn2 := wrapped.Contents[2]
	if len(turn2.Parts) != 2 || turn2.Parts[0].FunctionResult == nil || turn2.Parts[1].InlineData == nil {
		t.Fatalf("first user turn parts = %+v", turn2.Parts)
	}
	if !strings.Contains(string(turn2.Parts[0].FunctionResult.Content), antiCensorAttachmentText) {
		t.Errorf("attachment-only turn missing placeholder: %s", turn2.Parts[0].FunctionResult.Content)
	}
	// 最后一轮带文本+PDF：FunctionResult 附带 system-reminder，后跟 PDF Part
	lastUser := wrapped.Contents[len(wrapped.Contents)-1]
	if len(lastUser.Parts) != 2 || lastUser.Parts[0].FunctionResult == nil || lastUser.Parts[1].File == nil {
		t.Fatalf("last user turn parts = %+v", lastUser.Parts)
	}
	resText := string(lastUser.Parts[0].FunctionResult.Content)
	if !strings.Contains(resText, "分析这份PDF") || !strings.Contains(resText, "system-reminder") {
		t.Errorf("last user FunctionResult = %s", resText)
	}
	if wrapped.Tools.ToolConfig.Mode != "required" {
		t.Errorf("tool_config mode = %q, want required", wrapped.Tools.ToolConfig.Mode)
	}
}

func TestBuildAntiCensorRequestHistoryThought(t *testing.T) {
	baseContents := []Content{
		{Role: RoleUser, Parts: []Part{{Text: "问题1"}}},
		{Role: RoleAssistant, Parts: []Part{{Thought: true, Text: strings.Repeat("思", 400)}, {Text: "回答1"}}},
		{Role: RoleUser, Parts: []Part{{Text: "问题2"}}},
	}

	// 默认开启思考时：保留并截断历史 Thought
	wrapped, err := buildAntiCensorRequest(GenerateRequest{
		Model:    "gemini-3.8-flash",
		Contents: baseContents,
		Config:   GenerationConfig{ReasoningEffort: "medium"},
	})
	if err != nil {
		t.Fatal(err)
	}
	modelTurn := wrapped.Contents[3]
	if len(modelTurn.Parts) != 2 || !modelTurn.Parts[0].Thought || modelTurn.Parts[1].FunctionCall == nil {
		t.Fatalf("expected [Thought, FunctionCall], got %+v", modelTurn.Parts)
	}
	if got := len([]rune(modelTurn.Parts[0].Text)); got != antiCensorHistoryMaxThoughtRunes {
		t.Fatalf("trimmed thought runes = %d, want %d", got, antiCensorHistoryMaxThoughtRunes)
	}

	// reasoning_effort=none 或 thinking_budget=0 时不注入历史 Thought
	zero := int64(0)
	for _, cfg := range []GenerationConfig{{ReasoningEffort: "none"}, {ThinkingBudget: &zero}} {
		noThink, err := buildAntiCensorRequest(GenerateRequest{
			Model:    "gemini-3.8-flash",
			Contents: baseContents,
			Config:   cfg,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(noThink.Contents[3].Parts) != 1 || noThink.Contents[3].Parts[0].Thought {
			t.Fatalf("cfg %+v should not inject history thought, got %+v", cfg, noThink.Contents[3].Parts)
		}
	}
}

func TestAntiCensorFilterEarlyFallbackStreaming(t *testing.T) {
	filter := &antiCensorFilter{}
	var events []Event
	send := func(event Event) error {
		events = append(events, event)
		return nil
	}
	// 超过 120 字节纯文本时应在 EventFinish 之前就流式放行
	longPlain := strings.Repeat("这是一段模型未调用工具直接输出的纯文本流。", 4)
	if err := filter.forward(Event{Kind: EventText, Part: Part{Text: longPlain}}, send); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != EventText || events[0].Text != longPlain {
		t.Fatalf("expected immediate fallback flush, got %+v", events)
	}
	// 后续纯文本应继续实时透传
	if err := filter.forward(Event{Kind: EventText, Part: Part{Text: "后续片段"}}, send); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1].Text != "后续片段" {
		t.Fatalf("expected live streaming after fallback, got %+v", events)
	}
}

func TestAntiCensorFilterSuppressesPostContentReasoningAndPreservesContinuationFallback(t *testing.T) {
	filter := &antiCensorFilter{}
	var events []Event
	send := func(event Event) error {
		events = append(events, event)
		return nil
	}

	// 第 1 轮：先思考，再通过工具输出前半段
	if err := filter.forward(Event{Kind: EventReasoning, Part: Part{Text: "首轮思考", Thought: true}}, send); err != nil {
		t.Fatal(err)
	}
	if err := filter.forward(Event{Kind: EventToolCall, Part: Part{FunctionCall: &FunctionCall{
		Name:      antiCensorToolName,
		Arguments: json.RawMessage(`{"display_stream":"前半段正文","more":true}`),
	}}}, send); err != nil {
		t.Fatal(err)
	}
	// 第 1 轮正文开始后偶发穿插的思考应被隐藏
	if err := filter.forward(Event{Kind: EventReasoning, Part: Part{Text: "交错思考", Thought: true}}, send); err != nil {
		t.Fatal(err)
	}

	// 进入第 2 轮自动续接：续接轮思考应隐藏，且若续接轮退化为纯文本不应被首轮 emittedTool 吞掉
	filter.startContinuationRound()
	if err := filter.forward(Event{Kind: EventReasoning, Part: Part{Text: "续接思考", Thought: true}}, send); err != nil {
		t.Fatal(err)
	}
	if err := filter.forward(Event{Kind: EventText, Part: Part{Text: "后半段纯文本兜底"}}, send); err != nil {
		t.Fatal(err)
	}
	if err := filter.forward(Event{Kind: EventFinish, FinishReason: "stop"}, send); err != nil {
		t.Fatal(err)
	}

	if len(events) != 4 {
		t.Fatalf("expected 4 events [Reasoning, Text1, Text2, Finish], got %d: %+v", len(events), events)
	}
	if events[0].Kind != EventReasoning || events[0].Text != "首轮思考" {
		t.Fatalf("event[0] = %+v, want 首轮思考", events[0])
	}
	if events[1].Kind != EventText || events[1].Text != "前半段正文" {
		t.Fatalf("event[1] = %+v, want 前半段正文", events[1])
	}
	if events[2].Kind != EventText || events[2].Text != "后半段纯文本兜底" {
		t.Fatalf("event[2] = %+v, want 后半段纯文本兜底", events[2])
	}
	if events[3].Kind != EventFinish {
		t.Fatalf("event[3] = %+v, want EventFinish", events[3])
	}
}

func TestResolveGenerationSettingsBudgetEffort(t *testing.T) {
	defaults := GenerationDefaults{
		Thinking:       true,
		ThinkingBudget: true,
		ThinkingLevel:  false,
	}
	cases := []struct {
		effort string
		want   int64
	}{
		{"none", 0},
		{"minimal", 512},
		{"low", 1024},
		{"medium", 8192},
		{"high", 16384},
		{"max", 24576},
	}
	for _, tc := range cases {
		settings, err := resolveGenerationSettings(GenerationConfig{ReasoningEffort: tc.effort}, defaults)
		if err != nil {
			t.Fatalf("effort %q error: %v", tc.effort, err)
		}
		if settings.thinking == nil || settings.thinking.budget == nil || *settings.thinking.budget != tc.want {
			t.Errorf("effort %q budget = %+v, want %d", tc.effort, settings.thinking, tc.want)
		}
	}
}
