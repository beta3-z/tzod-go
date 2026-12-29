package client

import "fmt"

// languages of the interface. The texts in the code are in English, the first
// one, and serve as keys for the others.
var languages = []string{"en", "ru"}

var languageNames = map[string]string{"en": "English", "ru": "Русский"}

// tr translates a text into the chosen language. A text without a translation
// stays as it is.
func (a *assets) tr(text string) string {
	if a.lang == "ru" {
		if s, ok := russian[text]; ok {
			return s
		}
	}
	return text
}

// trf translates a format and fills it in.
func (a *assets) trf(format string, args ...any) string {
	return fmt.Sprintf(a.tr(format), args...)
}

var russian = map[string]string{
	// Menus.
	"TANK: ZONE OF DEATH": "ТАНК: ЗОНА СМЕРТИ",
	"Play with bots":      "Играть с ботами",
	"Campaign":            "Кампания",
	"Join a server":       "Подключиться",
	"Settings":            "Настройки",
	"Host a server":       "Создать сервер",
	"Quit":                "Выход",
	"Back":                "Назад",
	"Map":                 "Карта",
	"Bots":                "Ботов",
	"Difficulty":          "Сложность",
	"easy":                "новичок",
	"medium":              "средний",
	"hard":                "ветеран",
	"Frag limit":          "Лимит фрагов",
	"Time limit, min":     "Лимит минут",
	"none":                "нет",
	"Night":               "Ночь",
	"yes":                 "да",
	"no":                  "нет",
	"Start":               "Поехали!",
	"Host":                "Создать",
	"New server":          "Новый сервер",
	"Address":             "Адрес",
	"Connecting...":       "Соединение...",
	"Cancel":              "Отмена",
	"Language":            "Язык",
	"Name":                "Имя",
	"Tank":                "Танк",
	"Class":               "Класс",
	"heavy":               "тяжёлый",
	"normal":              "обычный",
	"Steering":            "Управление",
	"by screen":           "по экрану",
	"by tank":             "танковое",
	"Sound":               "Звук",
	"Music":               "Музыка",
	"Full screen":         "Полный экран",
	"Pause":               "Пауза",
	"Resume":              "Продолжить",
	"Leave the game":      "Выйти в меню",

	// Notices.
	"Address for other players: %s (port 8080)": "Адрес для других игроков: %s (порт 8080)",
	"Connecting to %s":                          "Подключаюсь к %s",
	"Starting the game":                         "Запускаю игру",
	"Starting the scenario":                     "Запускаю сценарий",
	"Connection lost, attempt %d of %d":         "Связь потеряна, попытка %d из %d",
	"The connection is closed":                  "Соединение закрыто",
	"No connection: %s":                         "Нет связи: %s",
	"Error: %s":                                 "Ошибка: %s",
	"a browser cannot be a server":              "браузер не может быть сервером",
	"the server sent messages in a wrong order": "сервер нарушил порядок сообщений",
	"the server runs at another speed":          "сервер работает с другой скоростью",
	"bad map name %q":                           "недопустимое имя карты %q",
	"no map %q":                                 "нет карты %q",
	"map %q differs from the one on the server": "карта %q отличается от карты на сервере",

	// Game.
	"Map %s":                            "Карта %s",
	"%s joined the game":                "%s в игре",
	"%s left the game":                  "%s покинул игру",
	"%s died":                           "%s погиб",
	"%s destroyed themselves":           "%s уничтожил сам себя",
	"%s destroyed a teammate, %s":       "%s уничтожил союзника %s",
	"%s destroyed %s":                   "%s уничтожил %s",
	"The round is over. Next one in %d": "Раунд окончен. Следующий через %d",
	"Wait to respawn...":                "Ждите появления...",
	"Find a weapon: just drive over it": "Найдите оружие: просто наедьте на него",
	"Player":                            "Игрок",
	"Player (up to %d)":                 "Игрок (до %d)",
	"Team":                              "Команда",
	"Score":                             "Счёт",
	"Deaths":                            "Гибели",
}
