package service

import (
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const openAIResponsesDiagnosticIDKey = "openai_responses_diagnostic_id"

// LogOpenAIResponsesInputShape records the conversation and tool structure of an
// HTTP Responses request. The My Windows test key also gets redacted item details.
func LogOpenAIResponsesInputShape(c *gin.Context, body []byte) {
	id := resolveUsageBillingRequestID(c.Request.Context(), "")
	c.Set(openAIResponsesDiagnosticIDKey, id)
	payload := gjson.ParseBytes(body)
	kinds := map[string]int{}
	recent := make([]string, 0, 8)
	input := payload.Get("input")
	if input.Type == gjson.String {
		kinds["text"] = 1
	}
	for _, item := range input.Array() {
		kind := item.Get("type").String()
		if kind == "" {
			kind = "message"
		}
		if role := item.Get("role").String(); role != "" {
			kind += ":" + role
		}
		kinds[kind]++
		if len(recent) == cap(recent) {
			copy(recent, recent[1:])
			recent = recent[:len(recent)-1]
		}
		if callID := item.Get("call_id").String(); callID != "" {
			kind += ":" + callID
		}
		recent = append(recent, kind)
	}
	tools := payload.Get("tools").Array()
	toolNames := make([]string, 0, min(len(tools), 24))
	for _, tool := range tools[:min(len(tools), 24)] {
		name := tool.Get("name").String()
		if name == "" {
			name = tool.Get("type").String()
		}
		toolNames = append(toolNames, name)
	}
	toolChoice := payload.Get("tool_choice")
	toolChoiceType := toolChoice.Get("type").String()
	if toolChoice.Type == gjson.String {
		toolChoiceType = toolChoice.String()
	}
	logger.LegacyPrintf(
		"service.openai_gateway",
		"[OpenAI] Responses diagnostic input request_id=%q path=%q model=%q stream=%t previous_response_id=%q reasoning_effort=%q input_kinds=%v recent_input=%q tool_count=%d tools=%q tool_choice_type=%q",
		id, c.Request.URL.Path, payload.Get("model").String(), payload.Get("stream").Bool(),
		payload.Get("previous_response_id").String(), payload.Get("reasoning.effort").String(),
		kinds, recent, len(tools), toolNames, toolChoiceType,
	)
	if !openAIResponsesDetailedDiagnostics(c) {
		return
	}
	logOpenAIResponsesDiagnosticDetail(id, "input", -1, "instructions", payload.Get("instructions"))
	logOpenAIResponsesDiagnosticDetail(id, "input", -1, "tools", payload.Get("tools"))
	if input.Type == gjson.String {
		logOpenAIResponsesDiagnosticDetail(id, "input", 0, "message", input)
	}
	for index, item := range input.Array() {
		kind := item.Get("type").String()
		if kind == "" {
			kind = "message"
		}
		logOpenAIResponsesDiagnosticDetail(id, "input", index, kind, item)
	}
}

func openAIResponsesDetailedDiagnostics(c *gin.Context) bool {
	apiKey := getAPIKeyFromContext(c)
	return apiKey != nil && apiKey.Name == "My Windows"
}

func logOpenAIResponsesDiagnosticDetail(id, direction string, index int, kind string, item gjson.Result) {
	if !item.Exists() || kind == "reasoning" || kind == "image_generation_call" {
		return
	}
	var detail string
	if item.Type == gjson.String {
		encoded, _ := json.Marshal(redactContentModerationSecrets(item.String()))
		detail = string(encoded)
	} else {
		detail = RedactAuditBody([]byte(item.Raw), "application/json")
		detail = redactContentModerationSecrets(detail)
	}
	logger.LegacyPrintf("service.openai_gateway",
		"[OpenAI] Responses diagnostic detail request_id=%q direction=%q index=%d type=%q call_id=%q detail=%q",
		id, direction, index, kind, item.Get("call_id").String(), detail)
}

func logOpenAIResponsesOutputEvent(c *gin.Context, payload []byte, event string) {
	switch event {
	case "response.output_item.done", "response.completed", "response.done", "response.failed", "response.incomplete":
	default:
		return
	}
	id := c.GetString(openAIResponsesDiagnosticIDKey)
	if id == "" {
		return
	}
	if event == "response.output_item.done" {
		item := gjson.GetBytes(payload, "item")
		logger.LegacyPrintf("service.openai_gateway",
			"[OpenAI] Responses diagnostic item request_id=%q type=%q name=%q namespace=%q call_id=%q role=%q status=%q",
			id, item.Get("type").String(), item.Get("name").String(), item.Get("namespace").String(),
			item.Get("call_id").String(), item.Get("role").String(), item.Get("status").String())
		if openAIResponsesDetailedDiagnostics(c) {
			logOpenAIResponsesDiagnosticDetail(id, "output", int(gjson.GetBytes(payload, "output_index").Int()), item.Get("type").String(), item)
		}
		return
	}
	response := gjson.GetBytes(payload, "response")
	logger.LegacyPrintf("service.openai_gateway",
		"[OpenAI] Responses diagnostic terminal request_id=%q event=%q response_id=%q status=%q input_tokens=%d output_tokens=%d",
		id, event, response.Get("id").String(), response.Get("status").String(),
		response.Get("usage.input_tokens").Int(), response.Get("usage.output_tokens").Int())
}
