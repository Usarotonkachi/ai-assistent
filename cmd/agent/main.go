package main

import (
	"ai-assistent/pkg/agent"
	"ai-assistent/pkg/ai"
	"ai-assistent/pkg/browser"
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

func main() {
	err := godotenv.Load()
	if err != nil {
		log.Println(".env файл не найден, используем системные переменные")
	}

	anthropicKey := os.Getenv("ANTHROPIC_API_KEY")
	if anthropicKey == "" {
		fmt.Println("❌ Ошибка: переменная окружения ANTHROPIC_API_KEY не установлена")
		return
	}

	aiClient := ai.NewAnthropicClient(anthropicKey, "claude-sonnet-4-5-20250929")

	browserCtrl, err := browser.NewBrowserController(aiClient)
	if err != nil {
		panic(err)
	}
	defer browserCtrl.Close()

	ag := agent.NewAgent(aiClient, browserCtrl)

	fmt.Println("🤖 Агент запущен. Введите задачу (можно с пробелами). Для выхода введите 'exit' или 'quit':")

	reader := bufio.NewReader(os.Stdin)
	ctx := context.Background()

	for {
		fmt.Print("\n> ")
		goal, _ := reader.ReadString('\n')
		goal = strings.TrimSpace(goal)
		if goal == "" {
			continue
		}
		if goal == "exit" || goal == "quit" {
			fmt.Println("👋 Завершение работы агента...")
			break
		}
		fmt.Printf("📋 Получена задача: %q\n", goal)
		ag.Run(ctx, goal)
		fmt.Println("✅ Задача выполнена. Ожидаю следующую команду...")
	}
}
