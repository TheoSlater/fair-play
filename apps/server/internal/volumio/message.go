package volumio

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var (
	userMessageRe = regexp.MustCompile(`"userMessage"\s*:\s*("(?:[^"\\]|\\.)*")`)
	tidalPrefixRe = regexp.MustCompile(`^.*?Could not get TIDAL Stream URL:\s*`)
	urlRe         = regexp.MustCompile(`https?://\S+`)
	secretRe      = regexp.MustCompile(`(?i)(token|authorization|cookie|password|secret)[\s=:]+[^\s,;]+`)
	controlRe     = regexp.MustCompile(`[\x00-\x1f\x7f]`)
	statusCodeRe  = regexp.MustCompile(`(?:got\s+|"status"\s*:\s*)([45]\d\d)`)
)

// ProviderMessage is provider_errors.message: it keeps a provider's useful
// explanation and HTTP status but never its signed stream URL or tokens.
// ok is false where Python returned None.
func ProviderMessage(text, service string) (reason string, ok bool) {
	if len([]rune(text)) > 16000 {
		return "", false
	}
	if m := userMessageRe.FindStringSubmatch(text); m != nil {
		if json.Unmarshal([]byte(m[1]), &reason) != nil {
			return "", false
		}
	} else {
		reason = tidalPrefixRe.ReplaceAllString(text, "")
	}
	reason = urlRe.ReplaceAllString(reason, "[stream URL]")
	reason = secretRe.ReplaceAllString(reason, "${1}=[redacted]")
	reason = strings.TrimSpace(controlRe.ReplaceAllString(reason, " "))
	if r := []rune(reason); len(r) > 400 {
		reason = string(r[:400])
	}
	if reason == "" {
		return "", false
	}
	code := ""
	if m := statusCodeRe.FindStringSubmatch(text); m != nil {
		code = fmt.Sprintf(" (HTTP %s)", m[1])
	}
	return fmt.Sprintf("%s: %s%s", service, reason, code), true
}
