// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ║        Modern, többhálózatos IRC-bot Go nyelven
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║
// ║  🌐 https://ynm.hu        – YnM főoldal
// ║  🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
// ║  🐳 https://bot.ynm.hu    – Docker verzió panelje
// ║  🧪 https://demo.ynm.hu   – Online demo
// ║  📊 https://uptime.ynm.hu – Bot uptime rangsor
// ║  💬 https://forum.ynm.hu  – Hivatalos fórum
// ║  🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
// ║
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ║
// ║  Minden jog fenntartva. A kód Márkus tulajdona;
// ║  terjesztése vagy módosítása csak a szerző írásos
// ║  engedélyével engedélyezett.
// ╚══════════════════════════════════════════════════════════

package YnMLang

import (
	"fmt"
)

func init() {
	fmt.Println(">> [YnMAdmin] Русский язык загружен")
	RegisterLanguage("Ru", map[MessageKey]string{
		MsgInfoDisplay:           "Ник: %s | Хост: %s | Добавил: %s | Язык: %s | Мой символ: %s | Приветствие: %s | Пароль: %s | Роль: %s | Email: %s | Создан: %s | Каналы: %s Консольный канал: %s ",
		MsgPasswordAccepted:      "🔐 Пароль принят.",
		MsgPasswordUpdated:       "🔁 Пароль обновлён.",
		MsgPasswordTooShort:      "❌ Пароль должен быть от 4 до 20 символов.",
		MsgPasswordPrivateOnly:   "❌ Устанавливайте пароль только в личном сообщении.",
		MsgIncorrectPassword:     "❌ Неверный текущий пароль.",
		MsgNoPasswordSet:         "❌ Пароль не установлен. Используйте: %s",
		MsgPasswordUsage:         "ℹ️ Использование: %s",
		MsgCharUpdated:           "Символ изменён на '%s'",
		MsgCharOneCharOnly:       "Ошибка: 'char' должен быть ровно одним символом.",
		MsgWelcomeUpdated:        "Приветствие изменено на '%s'",
		MsgLangUpdated:           "Язык изменён на '%s'",
		MsgInvalidLanguage:       "Ошибка: допустимые языки: En, Ro, Hu, Ru, De.",
		MsgUnknownField:          "Неизвестное поле. Допустимо: char, welcome, pass, lang.",
		MsgUpdateError:           "Ошибка обновления %s: %v",
		MsgUsageSet:              "Использование: %s",
		MsgAlreadyowner:          "Вы уже мой владелец!",
		MsgownerExists:           "Владелец уже зарегистрирован. Допустим только один владелец.",
		MsgNewowner:              "%s теперь мой владелец! (Зарегистрирован: %s)",
		MsgRegisterError:         "Ошибка: не удалось зарегистрировать владельца",
		MsgNoInfo:                "Информация о вас не найдена.",
		MsgErrorFetching:         "Ошибка получения информации.",
		MsgNotRegistered:         "Вы не зарегистрированы как владелец.",
		MsgPasswordNotSet:        "Не установлен",
		MsgPasswordSet:           "✅",
		MsgNoPermission:          "У вас нет прав просматривать данные других пользователей.",
		MsgInfoDisplayWithAccess: "Ник: %s | Хост: %s | Добавил: %s | Язык: %s | Мой символ: %s | Приветствие: %s | Пароль: %s | Приглашения: %s | Доступ: %s | Создан: %s",

		MsgAutomodeChannelOnly:         "❌ Авторежим можно устанавливать только в каналах.",
		MsgInvalidAutomode:             "❌ Неверный авторежим. Допустимо: +v, +h, +o, off",
		MsgNoChannelAccess:             "❌ У вас нет доступа к этому каналу.",
		MsgAutomodeInsufficientPerm:    "❌ Вашего уровня прав (%s) недостаточно для этого авторежима.",
		MsgAutomodeUpdateError:         "❌ Ошибка обновления авторежима: %s",
		MsgAutomodeDisabled:            "✅ Авторежим отключён для %s",
		MsgAutomodeUpdated:             "✅ Авторежим установлен: %s для %s",
		MsgAutomodeUsage:               "Использование: %s",
		MsgBotNoPrivs:                  "У меня нет прав оператора в %s",
		MsgInvalidMode:                 "Неверная команда режима: %s",
		MsgModeApplied:                 "%s: применены режимы %s к %s",
		MsgBotNoOpPrivilege:            "У меня нет прав оператора в %s",
		MsgNoChannelModesImplemented:   "Отслеживание режимов канала не реализовано",
		MsgModeInfoChannelOnly:         "Эта команда доступна только в каналах",
		MsgErrorRetrievingSavedModes:   "Ошибка получения сохранённых режимов: %v",
		MsgNoSavedModes:                "Для этого канала нет сохранённых режимов",
		MsgSavedModesInfo:              "Сохранённые режимы: %s (установил: %s, время: %s)",
		MsgNoChannelModesSaved:         "Сохранённых режимов канала нет",
		MsgErrorRetrievingChannelModes: "Ошибка получения режимов канала: %v",
		MsgSavedChannelModes:           "Сохранённые режимы канала: %s",
		MsgChannelModeHelp:             "Использование режимов канала: !ynm set chmod <режимы> [параметры], напр. +k <ключ>, +l <лимит>, +i (только по приглашению), +m (модерируемый), +n (без внешних сообщений), +t (защита темы)",
		MsgAccessNone:                  "Доступ: <нет>",
		MsgAutomodeNone:                "Авторежим: нет",
		MsgNoUserInfo:                  "Нет информации о пользователе.",
		MsgownerOnly:                   "Эту команду могут использовать только пользователи с правами владельца.",
		MsgRoomAdded:                   "Канал: %s добавлен",
		MsgAddRoomError:                "Не удалось добавить канал: %s",
		MsgRoomCreated:                 "Канал успешно создан: %s",
		MsgRemoveRoomError:             "Не удалось удалить канал: %s",
		MsgRoomRemoved:                 "Канал успешно удалён: %s",
		MsgPassUpdated:                 "Пароль успешно обновлён.",

		MsgHostAdded:    "✅ Хост %s успешно добавлен.",
		MsgHostDeleted:  "✅ Хост %s успешно удалён.",
		MsgHostAddError: "❌ Ошибка добавления хоста: %s",
		MsgHostDelError: "❌ Ошибка удаления хоста: %s",

		MsgXPNone:          "%s, у вас пока нет XP. Пообщайтесь немного в канале! https://ynm-go.ynm.hu/stats",
		MsgXPSelf:          "%s, XP: %d, Уровень: %d, Ранг: %s, Сообщений: %d%s, https://ynm-go.ynm.hu/stats",
		MsgXPNextLevel:     " (до следующего уровня: %d XP)",
		MsgXPOther:         "XP пользователя %s: %d, Уровень: %d, Ранг: %s, Сообщений: %d, https://ynm-go.ynm.hu/stats",
		MsgXPOtherNone:     "У пользователя %s нет XP в этом канале. https://ynm-go.ynm.hu/stats",
		MsgXPRank:          "%s, Ранг: %s, Уровень: %d, XP: %d, Сообщений: %d, Позиция: #%d, https://ynm-go.ynm.hu/stats",
		MsgXPTopTitle:      "🏆 Таблица лидеров XP: ",
		MsgXPTopEntry:      "%s %s (%d XP, уровень %d) ",
		MsgXPNoData:        "В этом канале пока нет данных XP. https://ynm-go.ynm.hu/stats",
		MsgXPStats:         "📊 Статистика канала (%s): %d пользователей, %d всего XP, %d сообщений | Среднее: %d XP/пользователь, %d сообщений/пользователь https://ynm-go.ynm.hu/stats",
		MsgXPRanksTitle:    "📋 Доступные ранги: ",
		MsgXPRanksNone:     "В этом канале ранги не заданы.",
		MsgXPLevelUp:       "🎉 Поздравляем, %s! Вы достигли уровня %d! (%d XP, ранг %s) https://ynm-go.ynm.hu/stats",
		MsgLangSet:         "🌐 %s, ваш язык установлен: русский (ru). Ответы бота и !help будут на этом языке. Смена: !lang hu|ro|en|ru|de",
		MsgLangCurrent:     "🌐 %s, ваш текущий язык: %s. Использование: !lang hu|ro|en|ru|de",
		MsgLangInvalidCmd:  "🌐 %s, неизвестный язык: %s. Использование: !lang hu|ro|en|ru|de",
		MsgHelpHeader:      "📖 Справка YnM-Go — ваш уровень: %s | Язык: !lang hu|ro|en|ru|de",
		MsgHelpFooter:      "Подробнее: %shelp <команда> (напр. %shelp kell) | Веб: https://ynm-go.ynm.hu | Статистика: https://ynm-go.ynm.hu/stats",
		MsgHelpSentPrivate: "📖 %s, я отправил справку личным сообщением. Подробнее: %shelp <команда>",
		MsgHelpSentNotice:  "📖 %s, я отправил справку уведомлением (notice). Подробнее: %shelp <команда>",
		MsgHelpUnknown:     "Неизвестная команда: %s (используйте: %shelp)",
		MsgHelpNoPerm:      "Команда %s требует прав %s. Ваш уровень: %s.",
	})
}
