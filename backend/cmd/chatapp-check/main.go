// chatapp-check проверяет настройки ChatApp из переменных окружения CHATAPP_*:
// получает токен, выводит лицензии и подключённые мессенджеры, а с флагом -to
// отправляет тестовое сообщение в WhatsApp.
//
//	go run ./cmd/chatapp-check            # лицензии и типы мессенджеров
//	go run ./cmd/chatapp-check -to +77001234567
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/yerzat45/delivery/backend/internal/config"
	"github.com/yerzat45/delivery/backend/internal/notify"
)

func main() {
	to := flag.String("to", "", "номер для тестового сообщения, например +77001234567")
	text := flag.String("text", "Проверка уведомлений TMS", "текст тестового сообщения")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fail("настройки: %v", err)
	}
	c := &notify.ChatApp{
		BaseURL: cfg.ChatAppURL, Email: cfg.ChatAppEmail, Password: cfg.ChatAppPassword,
		AppID: cfg.ChatAppAppID, LicenseID: cfg.ChatAppLicenseID, Messenger: cfg.ChatAppMessenger,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	lic, err := c.Licenses(ctx)
	if err != nil {
		fail("лицензии: %v", err)
	}
	var pretty bytes.Buffer
	_ = json.Indent(&pretty, lic, "", "  ")
	fmt.Println("Лицензии:")
	fmt.Println(pretty.String())

	if *to == "" {
		return
	}
	id, err := c.Send(ctx, *to, *text, "tms-check")
	if err != nil {
		fail("отправка: %v", err)
	}
	fmt.Printf("Отправлено через %s, лицензия %s, id сообщения %s\n", c.Messenger, c.LicenseID, id)
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}
