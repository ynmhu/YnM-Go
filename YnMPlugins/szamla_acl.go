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

// Számla ACL: minden felhasználónak külön, izolált számlatára van
// (bills.owner_account). A tár tulajdonosa adhat más, bot-joggal
// rendelkező felhasználónak view/edit/add/delete/pay jogot a saját
// tárához, például Jóska (op) Eszternek (vip):
//
//   !szamla acl add Eszter view,pay
//   !szamla acl lista
//   !szamla acl torol Eszter
//   !szamla acl enyem
//
// Megosztott tár elérése @tulajdonos jelöléssel:
//   !számlák @Joska
//   !szamla @Joska lista
//   !viz @Joska 500
//   !kesz @Joska viz
//
// Alapjogok: a bot owner mindent lát/kezel; admin és minden VIP/op/mod
// a saját tárát kezeli teljesen. Más tárához adminnak sincs alapjoga,
// csak ACL-lel — így egyik felhasználó nem tud bekavarni a másiknak.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMModule"
)

type billPermissions struct {
	View   bool
	Edit   bool
	Add    bool
	Delete bool
	Pay    bool
	Manage bool
}

func (p billPermissions) any() bool {
	return p.View || p.Edit || p.Add || p.Delete || p.Pay || p.Manage
}

func (p billPermissions) String() string { return p.stringLang("hu") }

func (p billPermissions) stringLang(lang string) string {
	var out []string
	if p.View {
		out = append(out, "view")
	}
	if p.Edit {
		out = append(out, "edit")
	}
	if p.Add {
		out = append(out, "add")
	}
	if p.Delete {
		out = append(out, "delete")
	}
	if p.Pay {
		out = append(out, "pay")
	}
	if p.Manage {
		out = append(out, "manage")
	}
	if len(out) == 0 {
		return ynmPickLang(lang, "nincs", "niciunul", "none", "нет", "keine")
	}
	return strings.Join(out, ",")
}

func billRoleLevel(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 4
	case "admin":
		return 3
	case "mod", "operator", "op":
		return 2
	case "vip":
		return 1
	default:
		return 0
	}
}

// billActor a megbízhatóan azonosított YnM-fiókot adja vissza.
// Nick önmagában nem elég: vagy a transport által feloldott Account,
// vagy a hostmaskhoz tartozó fiók számít (WhatsApp/slave/IRC login).
func (p *SzamlaPlugin) billActor(msg YnMIrC.Message) (string, int) {
	if p.admin == nil || p.admin.Db == nil {
		actor := strings.TrimSpace(msg.Account)
		if actor == "" {
			actor = strings.TrimSpace(msg.Nick)
		}
		return actor, 0
	}
	actor := ""
	var infoNick, infoHost string
	if strings.TrimSpace(msg.Account) != "" {
		if info, err := p.admin.Db.GetUserInfoByNick(msg.Account); err == nil && info != nil {
			actor, infoNick, infoHost = info.Nick, info.Nick, info.Hostmask
		} else {
			actor = strings.TrimSpace(msg.Account)
		}
	}
	if actor == "" {
		_, hostmask := YnMModule.GetEffectiveNickAndHost(p.admin, msg.Sender)
		if info, err := p.admin.Db.GetUserInfoByHost(hostmask); err == nil && info != nil {
			actor, infoNick, infoHost = info.Nick, info.Nick, info.Hostmask
		}
	}
	if actor == "" {
		return "", 0
	}
	level := 0
	if infoNick != "" {
		if role, err := p.admin.Db.GetUserRoleInChannel(infoNick, infoHost, ""); err == nil {
			level = billRoleLevel(role)
		}
	}
	for _, min := range []int{4, 3, 2, 1} {
		if level >= min {
			break
		}
		if hasLevel(p.admin, msg, min) {
			level = min
			break
		}
	}
	return actor, level
}

// billCanonicalUser egy regisztrált, bot-joggal (VIP+) rendelkező
// felhasználó kanonikus nevét adja vissza.
func (p *SzamlaPlugin) billCanonicalUser(raw, lang string) (string, int, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "@")
	if raw == "" {
		return "", 0, fmt.Errorf("%s", ynmPickLang(lang, "hiányzik a felhasználónév", "lipsește numele de utilizator", "the username is missing", "отсутствует имя пользователя", "der Benutzername fehlt"))
	}
	if p.admin == nil || p.admin.Db == nil {
		return raw, 1, nil
	}
	info, err := p.admin.Db.GetUserInfoByNick(raw)
	if err != nil || info == nil {
		return "", 0, fmt.Errorf(ynmPickLang(lang, "%s nem regisztrált YnM felhasználó", "%s nu este utilizator YnM înregistrat", "%s is not a registered YnM user", "%s не является зарегистрированным пользователем YnM", "%s ist kein registrierter YnM-Benutzer"), raw)
	}
	role, _ := p.admin.Db.GetUserRoleInChannel(info.Nick, info.Hostmask, "")
	level := billRoleLevel(role)
	if level < 1 {
		return "", 0, fmt.Errorf(ynmPickLang(lang, "%s-nek előbb bot jogot kell adni (VIP/op/mod/admin), utána kaphat számla ACL jogot", "%s trebuie să primească mai întâi drept de bot (VIP/op/mod/admin), apoi poate primi drept ACL pentru facturi", "%s must first be given bot rights (VIP/op/mod/admin), then they can get bill ACL rights", "%s сначала нужно дать права бота (VIP/op/mod/admin), затем можно дать ACL-права на счета", "%s muss zuerst Bot-Rechte bekommen (VIP/op/mod/admin), dann kann er/sie Rechnungs-ACL-Rechte erhalten"), info.Nick)
	}
	return info.Nick, level, nil
}

func (p *SzamlaPlugin) billPermissionsFor(actor string, actorLevel int, workspace string) billPermissions {
	if actorLevel >= 4 { // bot owner: minden tár
		return billPermissions{View: true, Edit: true, Add: true, Delete: true, Pay: true, Manage: true}
	}
	if strings.EqualFold(actor, workspace) && actorLevel >= 1 {
		// Saját tár: admin/op/mod/VIP teljes joggal, ACL kezeléssel.
		return billPermissions{View: true, Edit: true, Add: true, Delete: true, Pay: true, Manage: true}
	}
	var perms billPermissions
	var view, edit, add, del, pay int
	err := p.db.QueryRow(`SELECT can_view, can_edit, can_add, can_delete, can_pay
		FROM bill_acl WHERE owner_account=? COLLATE NOCASE AND user_account=? COLLATE NOCASE`,
		workspace, actor).Scan(&view, &edit, &add, &del, &pay)
	if err != nil {
		return perms
	}
	perms.View = view != 0
	perms.Edit = edit != 0
	perms.Add = add != 0
	perms.Delete = del != 0
	perms.Pay = pay != 0
	return perms
}

func parseBillPermissions(raw, lang string) (billPermissions, error) {
	var perms billPermissions
	parts := strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool {
		return r == ',' || r == '+' || r == '|' || r == ' '
	})
	if len(parts) == 0 {
		return perms, fmt.Errorf("%s", ynmPickLang(lang, "hiányzik a jog (view,edit,add,delete,pay vagy mind)", "lipsește dreptul (view,edit,add,delete,pay sau mind)", "the permission is missing (view,edit,add,delete,pay or mind)", "отсутствует право (view,edit,add,delete,pay или mind)", "die Berechtigung fehlt (view,edit,add,delete,pay oder mind)"))
	}
	for _, part := range parts {
		switch foldHU(part) {
		case "view", "nez", "nezes", "lat", "lista":
			perms.View = true
		case "edit", "modosit", "modositas":
			perms.Edit = true
		case "add", "hozzaad", "hozzaadas", "uj":
			perms.Add = true
		case "delete", "del", "torol", "torles":
			perms.Delete = true
		case "pay", "fizet", "fizetes", "kesz":
			perms.Pay = true
		case "mind", "all", "full", "teljes":
			perms.View, perms.Edit, perms.Add, perms.Delete, perms.Pay = true, true, true, true, true
		default:
			return perms, fmt.Errorf(ynmPickLang(lang, "ismeretlen jog: %s (view,edit,add,delete,pay,mind)", "drept necunoscut: %s (view,edit,add,delete,pay,mind)", "unknown permission: %s (view,edit,add,delete,pay,mind)", "неизвестное право: %s (view,edit,add,delete,pay,mind)", "unbekannte Berechtigung: %s (view,edit,add,delete,pay,mind)"), part)
		}
	}
	// Aki bármit csinálhat a számlákkal, látnia is kell őket.
	if perms.Edit || perms.Add || perms.Delete || perms.Pay {
		perms.View = true
	}
	return perms, nil
}

func billACLHelpText(lang string) string {
	return ynmPickLang(lang,
		"🔐 Számla ACL: !szamla acl add <nick> view,pay | !szamla acl lista | !szamla acl torol <nick> | !szamla acl enyem | megosztott tár: !számlák @tulajdonos | !szamla @tulajdonos lista | !kesz @tulajdonos viz. Jogok: view,edit,add,delete,pay,mind.",
		"🔐 ACL facturi: !szamla acl add <nick> view,pay | !szamla acl lista | !szamla acl torol <nick> | !szamla acl enyem | spațiu partajat: !számlák @proprietar | !szamla @proprietar lista | !kesz @proprietar viz. Drepturi: view,edit,add,delete,pay,mind.",
		"🔐 Bill ACL: !szamla acl add <nick> view,pay | !szamla acl lista | !szamla acl torol <nick> | !szamla acl enyem | shared store: !számlák @owner | !szamla @owner lista | !kesz @owner viz. Permissions: view,edit,add,delete,pay,mind.",
		"🔐 ACL счетов: !szamla acl add <nick> view,pay | !szamla acl lista | !szamla acl torol <nick> | !szamla acl enyem | общее хранилище: !számlák @владелец | !szamla @владелец lista | !kesz @владелец viz. Права: view,edit,add,delete,pay,mind.", "🔐 Rechnungs-ACL: !szamla acl add <nick> view,pay | !szamla acl lista | !szamla acl torol <nick> | !szamla acl enyem | geteilter Speicher: !számlák @owner | !szamla @owner lista | !kesz @owner viz. Berechtigungen: view,edit,add,delete,pay,mind.")
}

// handleBillACL a !szamla acl ... parancsokat kezeli. A fields az
// "acl" utáni szavak. ACL-t csak a tár tulajdonosa (és a bot owner)
// kezelhet; admin más tárához nem adhat jogot magának sem.
func (p *SzamlaPlugin) handleBillACL(actor string, actorLevel int, fields []string, lang string) string {
	if len(fields) == 0 {
		return billACLHelpText(lang)
	}
	sub := foldHU(fields[0])
	rest := fields[1:]

	if sub == "enyem" || sub == "sajat" || sub == "nekem" {
		rows, err := p.db.Query(`SELECT owner_account, can_view, can_edit, can_add, can_delete, can_pay
			FROM bill_acl WHERE user_account=? COLLATE NOCASE ORDER BY owner_account`, actor)
		if err != nil {
			return ynmPickLang(lang, "🧾 Lekérdezési hiba: ", "🧾 Eroare de interogare: ", "🧾 Query error: ", "🧾 Ошибка запроса: ", "🧾 Abfragefehler: ") + err.Error()
		}
		defer rows.Close()
		var lines []string
		for rows.Next() {
			var owner string
			var view, edit, add, del, pay int
			if err := rows.Scan(&owner, &view, &edit, &add, &del, &pay); err != nil {
				continue
			}
			perms := billPermissions{View: view != 0, Edit: edit != 0, Add: add != 0, Delete: del != 0, Pay: pay != 0}
			lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "🔐 @%s számlái: %s", "🔐 Facturile lui @%s: %s", "🔐 @%s's bills: %s", "🔐 Счета @%s: %s", "🔐 Rechnungen von @%s: %s"), owner, perms.stringLang(lang)))
		}
		if len(lines) == 0 {
			return ynmPickLang(lang, "🔐 Nincs megosztott számlatárhoz jogod. Saját tár: !számlák", "🔐 Nu ai drept la niciun spațiu de facturi partajat. Spațiu propriu: !számlák", "🔐 You have no access to any shared bill store. Own store: !számlák", "🔐 У вас нет доступа ни к одному общему хранилищу счетов. Собственное: !számlák", "🔐 Du hast keinen Zugriff auf einen geteilten Rechnungsspeicher. Eigener Speicher: !számlák")
		}
		return strings.Join(append([]string{ynmPickLang(lang, "🔐 Megosztott számlatárak, amikhez jogod van:", "🔐 Spații de facturi partajate la care ai drept:", "🔐 Shared bill stores you have access to:", "🔐 Общие хранилища счетов, к которым у вас есть доступ:", "🔐 Geteilte Rechnungsspeicher, auf die du Zugriff hast:")}, lines...), "\n")
	}

	// Opcionális @tulajdonos jelölés (bot owner más tárát is kezelheti).
	workspace := actor
	if len(rest) > 0 && strings.HasPrefix(rest[0], "@") {
		owner, _, err := p.billCanonicalUser(rest[0], lang)
		if err != nil {
			return "🧾 " + err.Error()
		}
		workspace = owner
		rest = rest[1:]
	}
	if !p.billPermissionsFor(actor, actorLevel, workspace).Manage {
		return ynmPickLang(lang, "⛔ Számla ACL-t csak a számlatár tulajdonosa kezelhet.", "⛔ ACL-ul facturilor poate fi gestionat doar de proprietarul spațiului de facturi.", "⛔ Bill ACL can only be managed by the bill store owner.", "⛔ ACL счетов может управлять только владелец хранилища счетов.", "⛔ Rechnungs-ACL kann nur vom Besitzer des Rechnungsspeichers verwaltet werden.")
	}

	switch sub {
	case "lista", "list":
		rows, err := p.db.Query(`SELECT user_account, can_view, can_edit, can_add, can_delete, can_pay, granted_by
			FROM bill_acl WHERE owner_account=? COLLATE NOCASE ORDER BY user_account`, workspace)
		if err != nil {
			return ynmPickLang(lang, "🧾 Lekérdezési hiba: ", "🧾 Eroare de interogare: ", "🧾 Query error: ", "🧾 Ошибка запроса: ", "🧾 Abfragefehler: ") + err.Error()
		}
		defer rows.Close()
		var lines []string
		for rows.Next() {
			var user, grantedBy string
			var view, edit, add, del, pay int
			if err := rows.Scan(&user, &view, &edit, &add, &del, &pay, &grantedBy); err != nil {
				continue
			}
			perms := billPermissions{View: view != 0, Edit: edit != 0, Add: add != 0, Delete: del != 0, Pay: pay != 0}
			lines = append(lines, fmt.Sprintf(ynmPickLang(lang, "🔐 %s: %s (adta: %s)", "🔐 %s: %s (dat de: %s)", "🔐 %s: %s (granted by: %s)", "🔐 %s: %s (выдал: %s)", "🔐 %s: %s (vergeben von: %s)"), user, perms.stringLang(lang), grantedBy))
		}
		if len(lines) == 0 {
			return fmt.Sprintf(ynmPickLang(lang, "🔐 @%s számlatárához még senkinek nincs ACL joga. Adás: !szamla acl add <nick> view,pay", "🔐 Nimeni nu are încă drept ACL la spațiul de facturi al lui @%s. Acordare: !szamla acl add <nick> view,pay", "🔐 Nobody has ACL access to @%s's bill store yet. Grant: !szamla acl add <nick> view,pay", "🔐 Пока ни у кого нет ACL-доступа к хранилищу счетов @%s. Выдать: !szamla acl add <nick> view,pay", "🔐 Noch niemand hat ACL-Zugriff auf den Rechnungsspeicher von @%s. Vergeben: !szamla acl add <nick> view,pay"), workspace)
		}
		sort.Strings(lines)
		return strings.Join(append([]string{fmt.Sprintf(ynmPickLang(lang, "🔐 @%s számla ACL:", "🔐 ACL facturi @%s:", "🔐 @%s bill ACL:", "🔐 ACL счетов @%s:", "🔐 Rechnungs-ACL von @%s:"), workspace)}, lines...), "\n")
	case "add", "set", "hozzaad", "jog":
		if len(rest) < 2 {
			return ynmPickLang(lang, "🧾 Használat: !szamla acl add <nick> <view,edit,add,delete,pay|mind>", "🧾 Utilizare: !szamla acl add <nick> <view,edit,add,delete,pay|mind>", "🧾 Usage: !szamla acl add <nick> <view,edit,add,delete,pay|mind>", "🧾 Использование: !szamla acl add <nick> <view,edit,add,delete,pay|mind>", "🧾 Verwendung: !szamla acl add <nick> <view,edit,add,delete,pay|mind>")
		}
		target, _, err := p.billCanonicalUser(rest[0], lang)
		if err != nil {
			return "🧾 " + err.Error()
		}
		if strings.EqualFold(target, workspace) {
			return ynmPickLang(lang, "🧾 A tár tulajdonosának alapból teljes joga van, ACL nem kell.", "🧾 Proprietarul spațiului are implicit drepturi complete, nu este nevoie de ACL.", "🧾 The store owner has full rights by default, no ACL needed.", "🧾 Владелец хранилища по умолчанию имеет полные права, ACL не нужен.", "🧾 Der Speicherbesitzer hat standardmäßig volle Rechte, keine ACL nötig.")
		}
		perms, err := parseBillPermissions(strings.Join(rest[1:], ","), lang)
		if err != nil {
			return "🧾 " + err.Error()
		}
		_, err = p.db.Exec(`INSERT INTO bill_acl
			(owner_account, user_account, can_view, can_edit, can_add, can_delete, can_pay, granted_by, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(owner_account, user_account) DO UPDATE SET
				can_view=excluded.can_view, can_edit=excluded.can_edit,
				can_add=excluded.can_add, can_delete=excluded.can_delete,
				can_pay=excluded.can_pay, granted_by=excluded.granted_by,
				updated_at=excluded.updated_at`,
			workspace, target, boolInt(perms.View), boolInt(perms.Edit), boolInt(perms.Add),
			boolInt(perms.Delete), boolInt(perms.Pay), actor, time.Now().In(bucharestLoc))
		if err != nil {
			return ynmPickLang(lang, "🧾 Mentési hiba: ", "🧾 Eroare de salvare: ", "🧾 Save error: ", "🧾 Ошибка сохранения: ", "🧾 Speicherfehler: ") + err.Error()
		}
		return fmt.Sprintf(ynmPickLang(lang, "🔐 %s jogot kapott @%s számláihoz: %s. Elérés: !számlák @%s", "🔐 %s a primit drept la facturile lui @%s: %s. Acces: !számlák @%s", "🔐 %s was granted access to @%s's bills: %s. Access: !számlák @%s", "🔐 %s получил доступ к счетам @%s: %s. Доступ: !számlák @%s", "🔐 %s hat Zugriff auf die Rechnungen von @%s erhalten: %s. Zugriff: !számlák @%s"), target, workspace, perms.stringLang(lang), workspace)
	case "del", "delete", "torol", "remove", "levesz":
		if len(rest) < 1 {
			return ynmPickLang(lang, "🧾 Használat: !szamla acl torol <nick>", "🧾 Utilizare: !szamla acl torol <nick>", "🧾 Usage: !szamla acl torol <nick>", "🧾 Использование: !szamla acl torol <nick>", "🧾 Verwendung: !szamla acl torol <nick>")
		}
		target := strings.TrimPrefix(rest[0], "@")
		res, err := p.db.Exec(`DELETE FROM bill_acl
			WHERE owner_account=? COLLATE NOCASE AND user_account=? COLLATE NOCASE`, workspace, target)
		if err != nil {
			return ynmPickLang(lang, "🧾 Műveleti hiba: ", "🧾 Eroare de operațiune: ", "🧾 Operation error: ", "🧾 Ошибка операции: ", "🧾 Vorgangsfehler: ") + err.Error()
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Sprintf(ynmPickLang(lang, "🔐 %s-nek nincs ACL joga @%s számláihoz.", "🔐 %s nu are drept ACL la facturile lui @%s.", "🔐 %s has no ACL access to @%s's bills.", "🔐 У %s нет ACL-доступа к счетам @%s.", "🔐 %s hat keinen ACL-Zugriff auf die Rechnungen von @%s."), target, workspace)
		}
		return fmt.Sprintf(ynmPickLang(lang, "🔐 %s számla ACL joga levéve @%s táráról.", "🔐 Dreptul ACL al lui %s a fost retras de la spațiul lui @%s.", "🔐 %s's bill ACL access was removed from @%s's store.", "🔐 ACL-доступ %s к счетам удалён из хранилища @%s.", "🔐 Der Rechnungs-ACL-Zugriff von %s auf den Speicher von @%s wurde entfernt."), target, workspace)
	case "segitseg", "help":
		return billACLHelpText(lang)
	default:
		return billACLHelpText(lang)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
