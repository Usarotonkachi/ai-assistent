package browser

import (
	"ai-assistent/pkg/ai"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

type Element struct {
	Text     string
	Selector string
	Tag      string
}

type BrowserController struct {
	browser  *rod.Browser
	page     *rod.Page
	aiClient *ai.AnthropicClient
}

func NewBrowserController(сlient *ai.AnthropicClient) (*BrowserController, error) {
	// Пытаемся подключиться к уже запущенному Chrome на порту 9222
	fmt.Println("🔍 Ищу запущенный Chrome на порту 9222...")
	var browser *rod.Browser
	var err error

	// Пробуем найти существующий Chrome
	l := launcher.MustResolveURL("http://127.0.0.1:9222")
	if l != "" {
		fmt.Println("✅ Найден Chrome на порту 9222, подключаюсь...")
		browser = rod.New().ControlURL(l)
		err = browser.Connect()
		if err == nil {
			fmt.Println("✅ Подключен к существующему Chrome с вашим профилем")
		}
	}

	if browser == nil || err != nil {
		if err != nil {
			fmt.Printf("⚠️ Не удалось подключиться: %v\n", err)
		} else {
			fmt.Println("⚠️ Не найден запущенный Chrome с remote debugging.")
		}

		fmt.Println("💡 Запускаю новый Chrome. Для использования авторизованного профиля:")
		fmt.Println(" 1. Закройте все окна Chrome")
		fmt.Println(" 2. Запустите: /Applications/Google\\ Chrome.app/Contents/MacOS/Google\\ Chrome --remote-debugging-port=9222 --user-data-dir=\"$HOME/chrome-agent-profile\"")
		fmt.Println(" 3. Перезапустите агента")
		fmt.Println("")

		url := launcher.New().
			Headless(false).
			Set("user-data-dir", "./chrome-profile").
			Set("disable-blink-features", "AutomationControlled").
			Set("disable-infobars").
			Set("disable-notifications").
			Set("autoplay-policy", "no-user-gesture-required").
			MustLaunch()
		browser = rod.New().ControlURL(url).MustConnect()
	}

	// УНИВЕРСАЛЬНАЯ настройка разрешений через CDP
	_, permErr := browser.Call(context.Background(), "", "Browser.grantPermissions", map[string]interface{}{
		"permissions": []string{
			"geolocation",
			"notifications",
			"camera",
			"microphone",
		},
	})
	if permErr != nil {
		fmt.Println("⚠️ Не удалось установить автоматические разрешения (это нормально для старых Chrome)")
	} else {
		fmt.Println("✅ Автоматические разрешения установлены (геолокация, камера, микрофон, уведомления)")
	}

	// Получаем первую доступную страницу или создаём новую
	pages, err := browser.Pages()
	var p *rod.Page
	if err == nil && len(pages) > 0 {
		p = pages[0]
		fmt.Println("📄 Использую существующую вкладку")
	} else {
		p, _ = browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
		fmt.Println("📄 Создал новую вкладку")
	}

	return &BrowserController{browser: browser, page: p}, nil
}

func (b *BrowserController) Page() *rod.Page {
	return b.page
}

func (b *BrowserController) Close() {
	if b.browser != nil {
		b.browser.MustClose()
	}
}

func (b *BrowserController) OpenPage(url string) (*rod.Page, error) {
	newPage, err := b.browser.Page(proto.TargetCreateTarget{URL: url})
	if err != nil {
		return nil, err
	}
	b.page = newPage
	return newPage, nil
}

func (b *BrowserController) BuildSummary(p *rod.Page) string {
	res, _ := p.Eval(`() => document.title`)
	title := ""
	if res != nil {
		title = strings.Trim(res.Value.String(), "\"")
	}
	url := p.MustInfo().URL
	bodyEl, err := p.Element("body")
	if err != nil {
		return fmt.Sprintf("URL: %s\nTitle: %s", url, title)
	}
	bodyText, _ := bodyEl.Text()
	summary := fmt.Sprintf("URL: %s\nTitle: %s\n\nСодержимое страницы:\n%s", url, title, bodyText)
	if len(summary) > 4000 {
		summary = summary[:4000] + "\n...(обрезано)"
	}
	return summary
}

func (b *BrowserController) ExecuteAction(ctx context.Context, p *rod.Page, action string) bool {
	if action == "" {
		return false
	}
	parts := strings.SplitN(action, "|", 2)
	if len(parts) < 2 && parts[0] != "DONE" {
		fmt.Println("[Browser] Invalid action:", action)
		return false
	}
	b.page = p
	switch parts[0] {
	case "NAVIGATE":
		if err := b.Navigate(parts[1]); err != nil {
			fmt.Println("[Browser] NAVIGATE failed:", err)
		}
	case "CLICK":
		if err := b.Click(parts[1]); err != nil {
			fmt.Println("[Browser] CLICK failed:", err)
		}
	case "TYPE":
		sub := strings.SplitN(parts[1], "|", 2)
		if len(sub) == 2 {
			if err := b.Type(sub[0], sub[1]); err != nil {
				fmt.Println("[Browser] TYPE failed:", err)
			}
		}
	case "INSERT":
		sub := strings.SplitN(parts[1], "|", 2)
		if len(sub) != 2 {
			fmt.Println("[Browser] INSERT пропущен: недостаточно аргументов")
			return false
		}
		selector := sub[0]
		purpose := sub[1]
		if err := b.InsertGeneratedText(ctx, selector, purpose); err != nil {
			fmt.Printf("[Browser] Ошибка INSERT: %v\n", err)
			return false
		}
		return true
	case "CONFIRM":
		if len(parts) < 2 {
			fmt.Println("[Browser] CONFIRM missing message")
			return false
		}
		if ConfirmAction(parts[1]) {
			fmt.Println("[Browser] Пользователь подтвердил действие ✅")
		} else {
			fmt.Println("[Browser] Пользователь отклонил действие ❌")
		}
		return true
	case "DONE":
		fmt.Println("[Browser] DONE:", parts[1])
		return true
	default:
		fmt.Printf("[Browser] ⚠️ Неизвестная команда: %s\n", parts[0])
	}
	return false
}

func ConfirmAction(message string) bool {
	var input string
	fmt.Printf("%s (y/n): ", message)
	fmt.Scanln(&input)
	input = strings.ToLower(strings.TrimSpace(input))
	return input == "y" || input == "yes"
}

func (b *BrowserController) OpenModalAndInsert(selectorButton, purpose string) error {
	// 1. Кликаем по кнопке, которая открывает модалку
	if err := b.Click(selectorButton); err != nil {
		return fmt.Errorf("не удалось открыть модалку: %w", err)
	}

	// 2. Ждем появления модалки (textarea или input)
	var el *rod.Element
	timeout := time.After(5 * time.Second)
	tick := time.Tick(300 * time.Millisecond)
	for {
		select {
		case <-timeout:
			return fmt.Errorf("модалка не появилась за 5 секунд")
		case <-tick:
			elTmp, err := b.page.Element("textarea, input[type=text], input[type=email], input[type=message]")
			if err == nil && elTmp != nil {
				el = elTmp
				goto found
			}
		}
	}
found:
	// 3. Генерируем текст и вставляем
	text, err := b.generateText(context.Background(), purpose)
	if err != nil {
		return fmt.Errorf("ошибка генерации текста: %w", err)
	}
	if err := el.Input(text); err != nil {
		return fmt.Errorf("ошибка ввода текста: %w", err)
	}

	// 4. Кликаем кнопку отправки внутри модалки
	btn, err := b.page.ElementR("button", "(?i)submit|send|apply|откликнуться|confirm")
	if err != nil {
		return fmt.Errorf("не найдена кнопка подтверждения: %w", err)
	}
	if err := btn.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return fmt.Errorf("не удалось кликнуть по кнопке: %w", err)
	}

	fmt.Println("✅ Модальное окно успешно обработано")
	return nil
}

func (b *BrowserController) HandleModalFormSmart(p *rod.Page, purpose string) error {
	// 1️⃣ Ждем появления модального окна
	modal, err := p.Timeout(10*time.Second).ElementR("div", "(?i)modal|popup|dialog")
	if err != nil {
		return fmt.Errorf("модальное окно не найдено: %w", err)
	}
	modal.MustWaitVisible().MustWaitStable()

	// 2️⃣ Находим все текстовые поля внутри модалки
	fields, _ := modal.Elements("textarea, input[type=text], input[type=email], input[type=message]")
	if len(fields) == 0 {
		return fmt.Errorf("не найдено текстовых полей в модальном окне")
	}

	for _, field := range fields {
		// Генерируем текст через AI
		text, err := b.generateText(context.Background(), purpose)
		if err != nil {
			return fmt.Errorf("ошибка генерации текста: %w", err)
		}
		// Фокус и вставка текста
		field.MustClick()
		field.MustInput(text)
		time.Sleep(200 * time.Millisecond)
	}

	// 3️⃣ Ждем появления кнопки подтверждения
	btn, err := modal.ElementR("button", "(?i)submit|send|apply|откликнуться|confirm")
	if err != nil {
		return fmt.Errorf("кнопка подтверждения не найдена: %w", err)
	}
	btn.MustWaitVisible().MustWaitStable()
	btn.MustClick()

	fmt.Println("✅ Модальное окно обработано автоматически")
	return nil
}

func (b *BrowserController) HandleModalForm(p *rod.Page, purpose string) error {
	// Ищем текстовое поле (универсально)
	el, err := p.Element("textarea, input[type=text], input[type=email], input[type=message]")
	if err != nil {
		return fmt.Errorf("не найдено текстовое поле в модальном окне: %w", err)
	}

	// Генерируем текст через AI
	text, err := b.generateText(context.Background(), purpose)
	if err != nil {
		return fmt.Errorf("ошибка генерации текста: %w", err)
	}
	if err := el.Input(text); err != nil {
		return fmt.Errorf("ошибка ввода текста: %w", err)
	}

	// Ищем кнопку подтверждения (универсально)
	btn, err := p.ElementR("button", "(?i)submit|send|apply|откликнуться|confirm")
	if err != nil {
		return fmt.Errorf("не найдена кнопка подтверждения: %w", err)
	}
	if err := btn.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return fmt.Errorf("не удалось кликнуть по кнопке: %w", err)
	}

	fmt.Println("✅ Модальное окно успешно обработано")
	return nil
}

func (b *BrowserController) Navigate(url string) error {
	fmt.Println("[Browser] Navigating to:", url)
	if err := b.page.Navigate(url); err != nil {
		return err
	}
	b.page.WaitLoad()

	// КРИТИЧНО: Ждем загрузки динамического контента
	time.Sleep(3 * time.Second)
	fmt.Println("[Browser] ⏳ Ждем загрузки динамического контента...")
	return nil
}

func (b *BrowserController) Click(selector string) error {
	var el *rod.Element
	var err error

	fmt.Printf("[Browser] Ищу элемент: %s\n", selector[:min(len(selector), 50)])
	if strings.HasPrefix(selector, "/") || strings.HasPrefix(selector, "(") {
		el, err = b.page.Timeout(5 * time.Second).ElementX(selector)
	} else {
		el, err = b.page.Timeout(5 * time.Second).Element(selector)
	}
	if err != nil {
		return fmt.Errorf("element not found: %v", err)
	}

	el.ScrollIntoView()
	el.WaitStable(time.Second)

	urlBefore := b.page.MustInfo().URL
	pagesBefore, _ := b.browser.Pages()
	numPagesBefore := len(pagesBefore)

	fmt.Println("[Browser] Кликаю...")
	if err := el.Timeout(3*time.Second).Click(proto.InputMouseButtonLeft, 1); err != nil {
		return err
	}

	var numPagesAfter int
	var pagesAfter rod.Pages
	for i := 0; i < 3; i++ {
		time.Sleep(500 * time.Millisecond)
		pagesAfter, _ = b.browser.Pages()
		numPagesAfter = len(pagesAfter)
		if numPagesAfter > numPagesBefore {
			break
		}
	}

	if numPagesAfter > numPagesBefore {
		lastPage := pagesAfter[len(pagesAfter)-1]
		b.page = lastPage
		fmt.Println("[Browser] ✓ Переключился на новую вкладку (клик открыл окно)")
		b.page.WaitLoad()
		time.Sleep(1 * time.Second)
	} else {
		time.Sleep(500 * time.Millisecond)
		urlAfter := b.page.MustInfo().URL
		if urlAfter != urlBefore {
			fmt.Printf("[Browser] ✓ Страница изменилась: %s → %s\n", urlBefore[:min(len(urlBefore), 50)], urlAfter[:min(len(urlAfter), 50)])
			b.page.WaitLoad()
			time.Sleep(1 * time.Second)
		}
	}

	return nil
}

func (b *BrowserController) Type(selector, text string) error {
	var el *rod.Element
	var err error

	fmt.Printf("[Browser] TYPE: Ищу поле %s...\n", selector[:min(len(selector), 50)])
	if strings.HasPrefix(selector, "/") || strings.HasPrefix(selector, "(") {
		// XPath селектор с таймаутом
		el, err = b.page.Timeout(5 * time.Second).ElementX(selector)
	} else {
		// CSS селектор с таймаутом
		el, err = b.page.Timeout(5 * time.Second).Element(selector)
	}

	if err != nil {
		fmt.Println("[Browser] TYPE failed: элемент не найден")
		return fmt.Errorf("element not found: %v", err)
	}

	fmt.Println("[Browser] TYPE: Кликаю на поле...")
	if err := el.Timeout(3*time.Second).Click(proto.InputMouseButtonLeft, 1); err != nil {
		fmt.Println("[Browser] TYPE failed: ошибка клика")
		return err
	}

	fmt.Printf("[Browser] TYPE: Ввожу '%s'...\n", text)
	if err := el.Timeout(3 * time.Second).Input(text); err != nil {
		fmt.Println("[Browser] TYPE failed: ошибка ввода")
		return err
	}

	fmt.Println("[Browser] TYPE: Нажимаю Enter...")
	// Автоматически нажимаем Enter после ввода текста
	err = b.page.Keyboard.Press('\r')
	if err != nil {
		fmt.Println("[Browser] TYPE failed: ошибка Enter")
	} else {
		fmt.Println("[Browser] ✓ TYPE успешно")
	}

	time.Sleep(1 * time.Second)
	return err
}

func (b *BrowserController) InsertGeneratedText(ctx context.Context, selector, purpose string) error {
	fmt.Printf("🧠 Генерация текста для: %s\n", purpose)

	// 1. Генерируем текст через AI
	text, err := b.generateText(ctx, purpose)
	if err != nil {
		return fmt.Errorf("ошибка генерации текста: %w", err)
	}

	// 2. Находим поле
	el, err := b.page.Element(selector)
	if err != nil {
		return fmt.Errorf("элемент не найден: %w", err)
	}

	// 3. Вставляем текст
	if err := el.Input(text); err != nil {
		return fmt.Errorf("ошибка ввода текста: %w", err)
	}
	fmt.Println("✍️ Текст успешно вставлен в поле")

	// 4. Если рядом есть кнопка подтверждения (submit, send...), кликаем её
	btn, err := b.page.ElementR("button", "(?i)submit|send|apply|откликнуться|confirm")
	if err == nil && btn != nil {
		if err := btn.Click(proto.InputMouseButtonLeft, 1); err == nil {
			fmt.Println("✅ Нажата кнопка подтверждения")
		}
	}

	return nil
}

// вспомогательная функция генерации текста через Anthropic
func (b *BrowserController) generateText(ctx context.Context, purpose string) (string, error) {
	prompt := fmt.Sprintf(
		"Напиши содержательный текст для следующей цели:\n\n%s\n\n"+
			"Требования:\n- Пиши естественно, по-человечески\n- Не используй маркдаун\n- Без лишних комментариев, только сам текст\n",
		purpose,
	)

	// Используем подключённый AnthropicClient
	if b.aiClient == nil {
		return "", fmt.Errorf("AnthropicClient не инициализирован (aiClient == nil)")
	}

	response, err := b.aiClient.CallAnthropicAPI(ctx, prompt)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(response), nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// =========================
// SCAN CLICKABLE ELEMENTS
// =========================

func (b *BrowserController) ListClickableElements(p *rod.Page) []Element {
	time.Sleep(2 * time.Second)

	cookiePatterns := []string{"ok", "accept", "agree", "понятно", "принять", "согласен"}
	for _, pattern := range cookiePatterns {
		btn, _ := p.Timeout(1*time.Second).ElementR("button", "(?i)"+pattern)
		if btn != nil {
			if visible, _ := btn.Visible(); visible {
				btn.Click(proto.InputMouseButtonLeft, 1)
				time.Sleep(300 * time.Millisecond)
				break
			}
		}
	}

	for i := 0; i < 5; i++ {
		p.Mouse.Scroll(0, 1000, 20)
		time.Sleep(300 * time.Millisecond)
	}
	p.Mouse.Scroll(0, -3000, 30)

	els, _ := p.Elements("a, button, input, textarea, select, [role='button'], [role='link']")
	var results []Element
	var priority []Element
	var superPriority []Element

	for _, el := range els {
		txt, _ := el.Text()
		if txt == "" {
			if aria, _ := el.Attribute("aria-label"); aria != nil {
				txt = *aria
			}
		}
		if txt == "" {
			if title, _ := el.Attribute("title"); title != nil {
				txt = *title
			}
		}
		if txt == "" {
			continue
		}

		sel, _ := el.GetXPath(false)
		if sel == "" {
			continue
		}

		tag, _ := el.Eval("() => this.tagName.toLowerCase()")
		tagName := strings.Trim(tag.Value.String(), "\"")
		isPriority := false
		prefix := ""

		// Динамическая приоритизация
		if tagName == "input" || tagName == "textarea" {
			isPriority = true
			if placeholder, _ := el.Attribute("placeholder"); placeholder != nil {
				txt = "[" + tagName + "] " + *placeholder
			} else if inputType, _ := el.Attribute("type"); inputType != nil {
				txt = "[" + tagName + " type=" + *inputType + "]"
			} else {
				txt = "[" + tagName + "]"
			}

			txtLower := strings.ToLower(txt)
			isCoverLetterField := strings.Contains(txtLower, "letter") || strings.Contains(txtLower, "cover") ||
				strings.Contains(txtLower, "message") || strings.Contains(txtLower, "письм") || strings.Contains(txtLower, "сопроводительн") ||
				tagName == "textarea"

			if isCoverLetterField {
				txt = "✉️ " + txt
				prefix = "✉️ "
				elem := Element{Text: txt, Selector: sel, Tag: tagName}
				superPriority = append(superPriority, elem)
				continue
			}
		}

		if tagName == "button" {
			txtLower := strings.ToLower(txt)
			if len(txt) > 2 && len(txt) < 50 {
				actionWords := []string{"submit", "send", "apply", "respond", "search", "find", "buy", "add", "отправ", "откликн", "найти", "поиск", "купить", "добав", "letter", "cover", "message", "письм", "сопроводительн"}
				for _, word := range actionWords {
					if strings.Contains(txtLower, word) {
						isPriority = true
						break
					}
				}
			}
		}

		if tagName == "a" {
			href, _ := el.Attribute("href")
			dataQa, _ := el.Attribute("data-qa")
			txtLower := strings.ToLower(txt)
			wordCount := len(strings.Fields(txt))

			isContentLink := len(txt) > 30 && wordCount > 3

			if href != nil {
				hrefLower := strings.ToLower(*href)
				if strings.Contains(hrefLower, "/vacancy/") || strings.Contains(hrefLower, "/job/") || strings.Contains(hrefLower, "/career/") {
					prefix = "💼 "
					isPriority = true
				}
				if strings.Contains(hrefLower, "/product/") || strings.Contains(hrefLower, "/item/") || strings.Contains(hrefLower, "/p/") {
					prefix = "🛒 "
					isPriority = true
				}
				if strings.Contains(hrefLower, "/article/") || strings.Contains(hrefLower, "/post/") || strings.Contains(hrefLower, "/blog/") {
					prefix = "📝 "
					isPriority = true
				}
			}

			if dataQa != nil {
				qaLower := strings.ToLower(*dataQa)
				if strings.Contains(qaLower, "vacancy") || strings.Contains(qaLower, "job") {
					prefix = "💼 "
					isPriority = true
				}
			}

			coverLetterKeywords := []string{"letter", "cover", "приложить", "добавить письмо", "сопроводительн", "attach", "add message"}
			for _, keyword := range coverLetterKeywords {
				if strings.Contains(txtLower, keyword) {
					prefix = "✉️ "
					isPriority = true
					break
				}
			}

			if !isPriority && isContentLink {
				professionalTerms := []string{"developer", "engineer", "designer", "manager", "analyst", "разработчик", "инженер", "дизайнер", "менеджер", "аналитик", "программист", "специалист"}
				for _, term := range professionalTerms {
					if strings.Contains(txtLower, term) {
						prefix = "💼 "
						isPriority = true
						break
					}
				}
			}
		}

		elem := Element{Text: prefix + txt, Selector: sel, Tag: tagName}
		if isPriority {
			priority = append(priority, elem)
		} else {
			results = append(results, elem)
		}
	}

	all := append(superPriority, priority...)
	all = append(all, results...)
	if len(all) > 150 {
		all = all[:150]
	}

	return all
}
