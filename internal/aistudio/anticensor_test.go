package aistudio

import (
	"encoding/json"
	"strings"
	"testing"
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
	if err := validateAntiCensorInputs(withImage); err == nil {
		t.Error("image should be rejected")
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
	// 第二个工具调用（兼容 default_api: 前缀）立即流式下发，且自动补段落换行
	if err := filter.forward(Event{Kind: EventToolCall, FunctionCall: &FunctionCall{Name: "default_api:" + antiCensorToolName, Arguments: json.RawMessage(`{"display_stream":"第二段\n","more":true}`)}}, send); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1].Kind != EventText || events[1].Text != "\n\n第二段\n" {
		t.Fatalf("second chunk = %+v", events)
	}
	// 上一段已以换行结尾，下一段不重复补 \n\n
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
