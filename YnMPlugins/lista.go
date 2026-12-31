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

package ynm

// !lista bevásárlólista, perzisztens sqlite tárolással (data/lista.db).
//   !lista                 – lista kiírása
//   !lista tej, kenyér     – hozzáadás (vesszővel több is)
//   !lista add tej         – hozzáadás
//   !lista kesz tej        – kipipálás/eltávolítás (ékezettel is: kész)
//   !lista torol           – ürítés (admin)
// IRC-ről és WhatsApp hídról (kontakt nickjéről) is működik.
// Megjegyzés: ez a bot saját listája, a Muse közös bevásárlólistájával
// nem szinkronizálódik magától (nincs rá API végpont).

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
)

type listaItem struct {
	ID      int64
	Name    string
	AddedBy string
	AddedAt time.Time
}

type ListaPlugin struct {
	bot   *YnMIrC.Client
	admin *owner.YnmAdminPlugin
	db    *sql.DB
	mu    sync.Mutex
}

func NewListaPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin) *ListaPlugin {
	p := &ListaPlugin{bot: bot, admin: admin}
	db, err := sql.Open("sqlite3", "data/lista.db?_journal_mode=WAL&_sync=NORMAL&_timeout=5000")
	if err != nil {
		log.Printf("❌ Lista plugin DB hiba: %v", err)
		return p
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS lista_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		folded TEXT NOT NULL UNIQUE,
		added_by TEXT NOT NULL,
		added_at DATETIME NOT NULL
	)`); err != nil {
		log.Printf("❌ Lista plugin tábla hiba: %v", err)
		return p
	}
	p.db = db
	return p
}

func (p *ListaPlugin) Name() string             { return "Lista" }
func (p *ListaPlugin) OnTick() []YnMIrC.Message { return nil }
func (p *ListaPlugin) Start()                   {}
func (p *ListaPlugin) Stop()                    {}

// listaAdd hozzáad egy tételt; false, ha már rajta van a listán.
func (p *ListaPlugin) listaAdd(name, by string) (bool, error) {
	res, err := p.db.Exec(
		"INSERT OR IGNORE INTO lista_items (name, folded, added_by, added_at) VALUES (?, ?, ?, ?)",
		name, foldHU(name), by, time.Now())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// listaDone eltávolítja a tételt név alapján (ékezetfüggetlen,
// részleges egyezés is jó, ha egyértelmű). Visszaadja a törölt nevet.
func (p *ListaPlugin) listaDone(name, lang string) (string, error) {
	items, err := p.listaItems()
	if err != nil {
		return "", err
	}
	folded := foldHU(name)
	var match *listaItem
	for i := range items {
		if foldHU(items[i].Name) == folded {
			match = &items[i]
			break
		}
	}
	if match == nil {
		var partial []listaItem
		for _, item := range items {
			if strings.Contains(foldHU(item.Name), folded) {
				partial = append(partial, item)
			}
		}
		if len(partial) == 1 {
			match = &partial[0]
		} else if len(partial) > 1 {
			return "", fmt.Errorf("%s", ynmPickLang(lang, "több tétel is illik rá, pontosíts", "mai multe produse se potrivesc, precizează", "several items match, please be more specific", "подходит несколько товаров, уточните", "mehrere Einträge passen, bitte sei genauer"))
		}
	}
	if match == nil {
		return "", nil
	}
	_, err = p.db.Exec("DELETE FROM lista_items WHERE id = ?", match.ID)
	return match.Name, err
}

func (p *ListaPlugin) listaItems() ([]listaItem, error) {
	rows, err := p.db.Query("SELECT id, name, added_by, added_at FROM lista_items ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []listaItem
	for rows.Next() {
		var item listaItem
		if err := rows.Scan(&item.ID, &item.Name, &item.AddedBy, &item.AddedAt); err == nil {
			items = append(items, item)
		}
	}
	return items, rows.Err()
}

func formatLista(items []listaItem, lang string) []string {
	if len(items) == 0 {
		return []string{ynmPickLang(lang, "🛒 Bevásárlólista üres. Hozzáadás: !lista tej, kenyér", "🛒 Lista de cumpărături este goală. Adăugare: !lista lapte, pâine", "🛒 Shopping list is empty. Add: !lista milk, bread", "🛒 Список покупок пуст. Добавление: !lista молоко, хлеб", "🛒 Einkaufsliste ist leer. Hinzufügen: !lista Milch, Brot")}
	}
	lines := []string{fmt.Sprintf(ynmPickLang(lang, "🛒 Bevásárlólista (%d tétel):", "🛒 Lista de cumpărături (%d produse):", "🛒 Shopping list (%d items):", "🛒 Список покупок (%d товаров):", "🛒 Einkaufsliste (%d Einträge):"), len(items))}
	for i, item := range items {
		lines = append(lines, fmt.Sprintf("%d. %s (%s, %s)", i+1, item.Name,
			item.AddedBy, item.AddedAt.In(bucharestLoc).Format("01-02 15:04")))
	}
	lines = append(lines, ynmPickLang(lang, "Kész: !lista kesz <tétel>", "Gata: !lista kesz <produs>", "Done: !lista kesz <item>", "Готово: !lista kesz <товар>", "Erledigt: !lista kesz <item>"))
	return lines
}

func (p *ListaPlugin) HandleMessage(msg YnMIrC.Message) string {
	cmd, args, ok := parseBotCommand(msg.Text, ynmCmdPrefix(p.admin, msg))
	if !ok || cmd != "lista" {
		return ""
	}
	if p.db == nil {
		return ynmPick(ynmMsgNick(msg), "🛒 Lista nem elérhető (DB hiba).", "🛒 Lista nu este disponibilă (eroare DB).", "🛒 List unavailable (DB error).", "🛒 Список недоступен (ошибка БД).", "🛒 Liste nicht verfügbar (DB-Fehler).")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	nick := msg.Nick
	if nick == "" {
		nick = strings.Split(msg.Sender, "!")[0]
	}
	fields := strings.Fields(args)
	sub := ""
	if len(fields) > 0 {
		sub = foldHU(fields[0])
	}
	switch {
	case args == "" || sub == "lista":
		items, err := p.listaItems()
		if err != nil {
			return ynmPick(nick, "🛒 Lista hiba: ", "🛒 Eroare listă: ", "🛒 List error: ", "🛒 Ошибка списка: ", "🛒 Listenfehler: ") + err.Error()
		}
		return replyLines(p.bot, msg, formatLista(items, ynmLang(nick)))
	case sub == "torol" || sub == "urit" || sub == "clear":
		if !hasLevel(p.admin, msg, 3) {
			return ynmPick(nick, "🛒 A lista ürítése admin joghoz kötött.", "🛒 Golirea listei necesită drept de admin.", "🛒 Clearing the list requires admin rights.", "🛒 Очистка списка требует прав администратора.", "🛒 Zum Leeren der Liste sind Admin-Rechte erforderlich.")
		}
		if _, err := p.db.Exec("DELETE FROM lista_items"); err != nil {
			return ynmPick(nick, "🛒 Lista hiba: ", "🛒 Eroare listă: ", "🛒 List error: ", "🛒 Ошибка списка: ", "🛒 Listenfehler: ") + err.Error()
		}
		return ynmPick(nick, "🛒 Bevásárlólista ürítve.", "🛒 Lista de cumpărături a fost golită.", "🛒 Shopping list cleared.", "🛒 Список покупок очищен.", "🛒 Einkaufsliste geleert.")
	case sub == "kesz" || sub == "done" || sub == "ok":
		name := strings.TrimSpace(strings.Join(fields[1:], " "))
		if name == "" {
			return ynmPick(nick, "🛒 Használat: !lista kesz <tétel>", "🛒 Utilizare: !lista kesz <produs>", "🛒 Usage: !lista kesz <item>", "🛒 Использование: !lista kesz <товар>", "🛒 Verwendung: !lista kesz <item>")
		}
		removed, err := p.listaDone(name, ynmLang(nick))
		if err != nil {
			return "🛒 " + err.Error()
		}
		if removed == "" {
			return fmt.Sprintf(ynmPick(nick, "🛒 Nincs ilyen tétel a listán: %s", "🛒 Nu există acest produs pe listă: %s", "🛒 No such item on the list: %s", "🛒 Такого товара нет в списке: %s", "🛒 Kein solcher Eintrag auf der Liste: %s"), name)
		}
		items, _ := p.listaItems()
		return fmt.Sprintf(ynmPick(nick, "✅ %s kész, levéve a listáról. Maradt %d tétel.", "✅ %s gata, scos de pe listă. Au rămas %d produse.", "✅ %s done, removed from the list. %d items left.", "✅ %s готово, убрано из списка. Осталось товаров: %d.", "✅ %s erledigt, von der Liste entfernt. %d Einträge übrig."), removed, len(items))
	default:
		rest := args
		if sub == "add" || sub == "hozzaad" || sub == "+" {
			rest = strings.TrimSpace(strings.Join(fields[1:], " "))
		}
		var added, skipped []string
		for _, part := range strings.Split(rest, ",") {
			name := strings.TrimSpace(part)
			if name == "" || len([]rune(name)) > 80 {
				continue
			}
			ok, err := p.listaAdd(name, nick)
			if err != nil {
				return ynmPick(nick, "🛒 Lista hiba: ", "🛒 Eroare listă: ", "🛒 List error: ", "🛒 Ошибка списка: ", "🛒 Listenfehler: ") + err.Error()
			}
			if ok {
				added = append(added, name)
			} else {
				skipped = append(skipped, name)
			}
		}
		if len(added) == 0 && len(skipped) == 0 {
			return ynmPick(nick, "🛒 Használat: !lista tej, kenyér | !lista kesz tej", "🛒 Utilizare: !lista lapte, pâine | !lista kesz lapte", "🛒 Usage: !lista milk, bread | !lista kesz milk", "🛒 Использование: !lista молоко, хлеб | !lista kesz молоко", "🛒 Verwendung: !lista Milch, Brot | !lista kesz Milch")
		}
		items, _ := p.listaItems()
		line := ""
		if len(added) > 0 {
			line = fmt.Sprintf(ynmPick(nick, "🛒 Listára téve: %s (összesen %d tétel)", "🛒 Adăugat pe listă: %s (total %d produse)", "🛒 Added to the list: %s (%d items total)", "🛒 Добавлено в список: %s (всего товаров: %d)", "🛒 Zur Liste hinzugefügt: %s (%d Einträge insgesamt)"), strings.Join(added, ", "), len(items))
		}
		if len(skipped) > 0 {
			if line != "" {
				line += " | "
			}
			line += ynmPick(nick, "már rajta volt: ", "era deja pe listă: ", "already on the list: ", "уже было в списке: ", "bereits auf der Liste: ") + strings.Join(skipped, ", ")
		}
		return line
	}
}
