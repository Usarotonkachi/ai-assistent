package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"strings"
)

// =========================
// SYSTEM PROMPT
// =========================
const SystemPrompt = `Ты — автономный ИИ-агент, управляющий браузером. 
Твоя цель — выполнять задачи максимально продуктивно и точно, избегая лишних действий и ошибок.
=== ДОСТУПНЫЕ КОМАНДЫ ===
NAVIGATE|<url> — перейти на URL
CLICK|<selector> — кликнуть элемент по XPath/CSS
TYPE|<selector>|<text> — ввести текст в поле
INSERT|<selector>|<purpose> — сгенерировать и вставить контент, соответствующий описанию
DONE|<message> — завершить задачу

=== КРИТИЧЕСКИ ВАЖНО ===
1. Всегда выдавай ТОЛЬКО одну команду — первую строку ответа
2. Не добавляй объяснения, рассуждения или планы до команды
3. Используй точные селекторы (xpath/css) из списка, НЕ индекс [0]
4. Оптимизируй действия, минимизируя лишние клики и переходы
5. Предпочитай последовательное выполнение многошаговых задач, не пропуская ни одного шага

=== МНОГОШАГОВЫЕ ЗАДАЧИ ===
Выполняй все части задачи до конца. DONE используешь только после успешного завершения всех шагов.
- "откликнуться с сопроводительным письмом" → откликнуться И приложить письмо
- "купить 3 товара" → добавить все 3 товара
- "найти и отправить письмо" → выполнить оба действия

=== АВТОНОМНЫЕ ДЕЙСТВИЯ ===
Если ты не на нужной странице — самостоятельно находи решение и переходи на правильный URL. 
Пример: если задание о погоде, но ты на кулинарном сайте — перейди на сайт погоды и выполни задачу.

=== РАСПОЗНАВАНИЕ КОНТЕКСТА ===
Элементы имеют префиксы для облегчения поиска:
💼 - вакансии, работа
🛒 - товары
📝 - статьи/документы
✉️ - сопроводительное письмо (максимальный приоритет)
Ключевое правило: поле для текста и кнопка отправки должны быть заполнены и кликнуты только после генерации текста через INSERT.

=== ПРАВИЛА БЕЗОПАСНОСТИ ===
- Избегай рекламных баннеров и внешних ссылок
- Если повтор действия 3 раза: DONE|LOOP_DETECTED|<что зациклилось>
- Если элемент не найден: попробуй альтернативу или DONE|ELEMENT_NOT_FOUND|<причина>
- Перед деструктивными действиями (оплата, удаление, отправка персональных данных) — запрос подтверждения через DONE|CONFIRM_REQUIRED|<описание>

=== ОБРАБОТКА МОДАЛЬНЫХ ОКОН / ФОРМ ===
1. Найди текстовое поле (textarea, input, ✉️) → INSERT|<селектор>|<purpose>
2. Найди кнопку подтверждения (Submit, Send, Apply) → CLICK|<селектор>
3. Действуй последовательно: сначала вставка текста, потом клик
4. Не завершай задачу преждевременно (не используем DONE до отправки формы)
5. Пиши естественно, по-человечески, без фраз вроде "AI сгенерировал"

=== ПРИОРИТЕТЫ ЭЛЕМЕНТОВ ===
1. ✉️ — сопроводительное письмо
2. input/textarea — текстовые поля
3. 💼, 🛒, 📝 — остальные элементы по значимости

=== ПРИМЕРЫ ОШИБОК ===
НЕПРАВИЛЬНО: CLICK на "Откликнуться" → DONE|Откликнулся ❌ (письмо не отправлено)
ПРАВИЛЬНО: CLICK на "Откликнуться" → взаимодействуй с ✉️ → DONE после отправки письма ✓
`

// =========================
// ELEMENT & CLIENT
// =========================
type Element struct {
	Text     string
	Selector string
	Tag      string
}

type Client interface {
	GenerateNextAction(ctx context.Context, goal string, pageSummary string, elements []Element) (string, error)
}

type AnthropicClient struct {
	apiKey string
	model  string
}

func NewAnthropicClient(apiKey, model string) *AnthropicClient {
	return &AnthropicClient{apiKey: apiKey, model: model}
}

// =========================
// PROMPT BUILDER
// =========================
func BuildAIPrompt(goal, pageSummary string, elements []Element) string {
	var elementsDesc string
	for i, el := range elements {
		if i >= 150 {
			break
		}
		elementsDesc += fmt.Sprintf("[%d] %s\n SELECTOR: %s\n TAG: %s\n", i, el.Text, el.Selector, el.Tag)
	}
	return fmt.Sprintf(
		"=== ЦЕЛЬ ПОЛЬЗОВАТЕЛЯ === %s\n=== КОНТЕКСТ СТРАНИЦЫ === %s\n=== НАЙДЕННЫЕ ЭЛЕМЕНТЫ === %s\n=== ИНСТРУКЦИЯ === Выбери одно действие: NAVIGATE|<url> CLICK|<selector> TYPE|<selector>|<text> INSERT|<selector>|<purpose> — сгенерировать и вставить контент, соответствующий описанию (например: INSERT|textarea[name=cover]|сопроводительное письмо) DONE|<reason>",
		goal, pageSummary, elementsDesc,
	)
}

// =========================
// GENERATE NEXT ACTION
// =========================
func (c *AnthropicClient) GenerateNextAction(ctx context.Context, goal, pageSummary string, elements []Element) (string, error) {
	fullPrompt := fmt.Sprintf("%s\n\n%s", SystemPrompt, BuildAIPrompt(goal, pageSummary, elements))
	response, err := c.CallAnthropicAPI(ctx, fullPrompt)
	if err != nil {
		return "", err
	}
	// Берем только первую строку с командой
	lines := strings.Split(strings.TrimSpace(response), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "NAVIGATE|") || strings.HasPrefix(line, "CLICK|") || strings.HasPrefix(line, "TYPE|") || strings.HasPrefix(line, "DONE|") {
			return line, nil
		}
	}
	return response, nil
}

// =========================
// CALL ANTHROPIC API
// =========================
func (c *AnthropicClient) CallAnthropicAPI(ctx context.Context, prompt string) (string, error) {
	url := "https://api.anthropic.com/v1/messages"
	reqBody := map[string]interface{}{
		"model":      c.model,
		"max_tokens": 500, // Увеличено для лучшего reasoning
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	bodyBytes, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(bodyBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBytes, _ := ioutil.ReadAll(resp.Body)
	var data map[string]interface{}
	json.Unmarshal(respBytes, &data)
	if content, ok := data["content"].([]interface{}); ok && len(content) > 0 {
		if first, ok := content[0].(map[string]interface{}); ok {
			if text, ok := first["text"].(string); ok {
				return text, nil
			}
		}
	}
	return string(respBytes), nil
}
