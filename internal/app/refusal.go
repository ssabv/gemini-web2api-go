package app

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
)

// Match Gemini's refusal domain regardless of URL scheme, path, or surrounding
// wording, while excluding lookalike domains such as gemini.google.com.
var refusalDomain = regexp.MustCompile(`(?i)(^|[^a-z0-9-])gemini\.google($|[^a-z0-9.-]|\.($|[^a-z0-9-]))`)

const geminiRefusalCode = "upstream_refusal"

type GeminiRefusalError struct{}

func (*GeminiRefusalError) Error() string {
	return "upstream_refusal: Gemini response contains the gemini.google domain"
}

func isGeminiRefusal(text string) bool {
	return refusalDomain.MatchString(text)
}

func isGeminiRefusalError(err error) bool {
	var refusal *GeminiRefusalError
	return errors.As(err, &refusal)
}

func writeGeminiRefusalError(w http.ResponseWriter) {
	// 422 identifies an unusable upstream response. Never include the prompt or
	// refusal in the error, and leave retry/model routing to the API client.
	writeJSON(w, http.StatusUnprocessableEntity, map[string]interface{}{
		"error": map[string]string{
			"message": (&GeminiRefusalError{}).Error(),
			"type":    "upstream_response_error",
			"code":    geminiRefusalCode,
		},
	})
}

// Hold ordinary chat output until the final reply is checked, so a refusal
// cannot escape in an early content/reasoning delta. Media behavior is unchanged.
type checkedChatOutput struct {
	onText, onReasoning func(string)
	text, reasoning     strings.Builder
}

func newCheckedChatOutput(enabled bool, mc ModelConfig, onText, onReasoning func(string)) *checkedChatOutput {
	if !enabled || mc.Tool != 0 || (onText == nil && onReasoning == nil) {
		return nil
	}
	return &checkedChatOutput{onText: onText, onReasoning: onReasoning}
}

func (c *checkedChatOutput) accept() {
	if c == nil {
		return
	}
	if c.onReasoning != nil && c.reasoning.Len() > 0 {
		c.onReasoning(c.reasoning.String())
	}
	if c.onText != nil && c.text.Len() > 0 {
		c.onText(c.text.String())
	}
}

func rejectGeminiRefusal(text string, res *StreamResult) error {
	if !isGeminiRefusal(text) {
		return nil
	}
	if res != nil {
		res.Emitted = ""
		res.EmittedReasoning = ""
	}
	return &GeminiRefusalError{}
}
