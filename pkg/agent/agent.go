package agent

import (
	"ai-assistent/pkg/ai"
	"ai-assistent/pkg/browser"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type Agent struct {
	aiClient ai.Client
	browser  *browser.BrowserController
}

func NewAgent(aiClient ai.Client, browser *browser.BrowserController) *Agent {
	return &Agent{
		aiClient: aiClient,
		browser:  browser,
	}
}

func AutoFillCoverLetter(p *rod.Page, coverText string) error {
	// Ищем все textarea
	textareas, err := p.Elements("textarea")
	if err != nil || len(textareas) == 0 {
		return fmt.Errorf("textarea не найдено")
	}

	var target *rod.Element
	for _, el := range textareas {
		placeholder, _ := el.Attribute("placeholder")
		ariaLabel, _ := el.Attribute("aria-label")
		if (placeholder != nil && strings.Contains(strings.ToLower(*placeholder), "сопровод")) ||
			(ariaLabel != nil && strings.Contains(strings.ToLower(*ariaLabel), "cover")) {
			target = el
			break
		}
	}

	if target == nil {
		target = textareas[0] // если ничего не нашли — первое поле
	}

	if err := target.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return err
	}
	if err := target.Input(coverText); err != nil {
		return err
	}

	// Ищем кнопку отправки
	buttons, _ := p.Elements("button")
	var submit *rod.Element
	for _, btn := range buttons {
		disabled, _ := btn.Attribute("disabled")
		if disabled == nil {
			submit = btn
			break
		}
	}

	if submit == nil {
		return fmt.Errorf("активная кнопка отправки не найдена")
	}

	return submit.Click(proto.InputMouseButtonLeft, 1)
}

func (a *Agent) Run(ctx context.Context, goal string) {
	fmt.Println("🧠 Начинаю выполнение задачи:", goal)
	fmt.Println("📊 Максимум шагов: 100")

	page := a.browser.Page()
	if page == nil {
		page, _ = a.browser.OpenPage("https://www.google.com")
	}

	var actionHistory []string
	maxSteps := 100

	for step := 0; step < maxSteps; step++ {
		url := page.MustInfo().URL
		fmt.Printf("\n[Шаг %d/%d] Страница: %s\n", step+1, maxSteps, url)

		summary := a.browser.BuildSummary(page)
		browserElements := a.browser.ListClickableElements(page)
		fmt.Printf(" Найдено элементов: %d\n", len(browserElements))

		// DEBUG: показываем первые вакансии
		vacancyCount := 0
		fmt.Println(" 💼 Вакансии в списке:")
		for i, el := range browserElements {
			if strings.HasPrefix(el.Text, "💼") {
				vacancyCount++
				if vacancyCount <= 5 {
					maxLen := min(len(el.Text), 100)
					fmt.Printf(" [%d] %s\n", i, el.Text[:maxLen])
				}
			}
		}
		if vacancyCount == 0 {
			fmt.Println(" ⚠️ НЕТ вакансий в списке!")
		} else {
			fmt.Printf(" Всего вакансий: %d\n", vacancyCount)
		}

		// Показываем первые 150 элементов (супер-приоритет textarea + остальные)
		fmt.Printf(" 📋 Первые %d элементов:\n", min(150, len(browserElements)))
		for i := 0; i < 150 && i < len(browserElements); i++ {
			maxLen := min(len(browserElements[i].Text), 80)
			fmt.Printf(" [%d] %s\n", i, browserElements[i].Text[:maxLen])
		}

		// Конвертируем элементы в ai.Element
		aiElements := make([]ai.Element, len(browserElements))
		for i, el := range browserElements {
			aiElements[i] = ai.Element{
				Text:     el.Text,
				Selector: el.Selector,
				Tag:      el.Tag,
			}
		}

		// Добавляем историю последних 5 действий
		historyContext := ""
		if len(actionHistory) > 0 {
			start := 0
			if len(actionHistory) > 5 {
				start = len(actionHistory) - 5
			}
			historyContext = "\nПредыдущие действия:\n"
			for i := start; i < len(actionHistory); i++ {
				historyContext += fmt.Sprintf("%d. %s\n", i+1, actionHistory[i])
			}
		}

		// Проверяем на зацикливание - если последние 3 действия одинаковые
		if len(actionHistory) >= 3 {
			lastThree := actionHistory[len(actionHistory)-3:]
			if lastThree[0] == lastThree[1] && lastThree[1] == lastThree[2] {
				fmt.Println("⚠️ Обнаружено зацикливание! Последние 3 действия одинаковые:")
				fmt.Printf(" %s\n", lastThree[0])
				historyContext += "\n❗ВНИМАНИЕ: повторяется одно действие 3 раза подряд! Попробуй другой элемент или подход!\n"
			}
		}

		// Генерируем следующее действие через AI
		action, err := a.aiClient.GenerateNextAction(ctx, goal, summary+historyContext, aiElements)
		if err != nil {
			fmt.Println("❌ Ошибка AI:", err)
			break
		}
		fmt.Println("🤖 AI выбрал действие:", action)
		actionHistory = append(actionHistory, action)

		done := a.browser.ExecuteAction(ctx, page, action)
		if done {
			fmt.Println("✅ Задача завершена!")
			fmt.Printf("📈 Выполнено за %d шагов\n", step+1)
			break
		}

		// Обновляем текущую страницу (в случае новых вкладок)
		page = a.browser.Page()
		time.Sleep(1 * time.Second)
	}

	if len(actionHistory) >= maxSteps {
		fmt.Println("⚠️ Достигнут лимит шагов. Задача может быть не завершена.")
	}
}
