package security

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// SecurityFilter — простая система защиты, предотвращающая
// нежелательные действия (например, клик по опасным ссылкам).
type SecurityFilter struct {
	blockedDomains []string
	blockedWords   []string
}

// New создаёт фильтр с базовым набором ограничений.
func New() *SecurityFilter {
	return &SecurityFilter{
		blockedDomains: []string{
			"malware", "phishing", "tracker", "porn", "scam",
		},
		blockedWords: []string{
			"delete", "remove", "drop", "shutdown", "format", "bitcoin",
		},
	}
}

// IsSafeURL проверяет, безопасен ли URL.
func (s *SecurityFilter) IsSafeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}

	host := strings.ToLower(u.Host)
	for _, domain := range s.blockedDomains {
		if strings.Contains(host, domain) {
			return false
		}
	}

	// Блокируем JavaScript и неизвестные схемы
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return true
}

// SanitizeText очищает текст от потенциально опасных инструкций.
func (s *SecurityFilter) SanitizeText(input string) string {
	text := strings.ToLower(input)
	for _, w := range s.blockedWords {
		if strings.Contains(text, w) {
			re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(w))
			text = re.ReplaceAllString(text, "[BLOCKED]")
		}
	}
	return text
}

// ValidateAction проверяет, безопасно ли действие агента.
func (s *SecurityFilter) ValidateAction(action string) error {
	a := strings.ToLower(action)
	if strings.Contains(a, "javascript:") {
		return fmt.Errorf("обнаружен небезопасный код JavaScript")
	}
	if strings.Contains(a, "file://") {
		return fmt.Errorf("доступ к локальным файлам запрещён")
	}
	for _, w := range s.blockedWords {
		if strings.Contains(a, w) {
			return fmt.Errorf("обнаружено опасное слово: %s", w)
		}
	}
	return nil
}
