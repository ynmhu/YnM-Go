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

package whatsapp

// Owner-only user management from chat, source-dependent:
//
//	IRC:      !add <jog> <nick> <host|hostmask>  e.g. !add vip Arni *.ynm.hu
//	WhatsApp: !add <jog> <nick> <telefonszám>   e.g. !add vip Arni +407...
//	!add del <nick>                    unlink (source-scoped) + drop rights
//	!add list                          nicks + roles (no numbers)
//
// Roles: user (no rights), vip, mod/moderator, operator/op, admin.
// The owner grants rights; nobody can create another owner here.
// The phone -> account identity is saved into the private config
// (0600, gitignored) and the role into the bot DB under a synthetic
// WhatsApp hostmask, so the bot recognises the sender by phone
// number on WhatsApp. Phone numbers are never echoed in replies
// and never logged; the command itself is not relayed to IRC.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/YnMLang"

	"gopkg.in/yaml.v3"
)

// normalizeAddRole maps the owner's role words to stored roles.
func normalizeAddRole(word string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "user", "felhasznalo", "felhasználó":
		return "user", true
	case "vip":
		return "vip", true
	case "mod", "moderator", "moderátor":
		return "mod", true
	case "operator", "op", "operátor":
		return "operator", true
	case "admin":
		return "admin", true
	}
	return "", false
}

func roleDisplayNameLang(lang, role string) string {
	switch role {
	case "mod":
		return YnMLang.Pick(lang, "MOD (moderátor)", "MOD (moderator)", "MOD (moderator)", "MOD (модератор)", "MOD (Moderator)")
	case "user":
		return YnMLang.Pick(lang, "user (nincs joga)", "user (fără drepturi)", "user (no rights)", "user (без прав)", "Benutzer (keine Rechte)")
	default:
		return roleDisplayName(role)
	}
}

func roleDisplayName(role string) string {
	switch role {
	case "vip":
		return "VIP"
	case "mod":
		return "MOD (moderátor)"
	case "operator":
		return "OPERATOR"
	case "admin":
		return "ADMIN"
	case "owner":
		return "OWNER"
	default:
		return "user (nincs joga)"
	}
}

// normalizePhoneInput accepts +407..., 00407..., spaces/dashes and
// returns digits only (country code included), 7-15 digits.
func normalizePhoneInput(s string) (string, bool) {
	digits := extractPhoneNumber(s)
	digits = strings.TrimPrefix(digits, "00")
	if len(digits) < 7 || len(digits) > 15 {
		return "", false
	}
	return digits, true
}

func validAddNick(nick string) bool {
	if nick == "" || len([]rune(nick)) > 30 {
		return false
	}
	if strings.HasPrefix(nick, "#") || strings.HasPrefix(nick, "!") ||
		strings.HasPrefix(nick, "+") || strings.ContainsAny(nick, " \t@,") {
		return false
	}
	return true
}

func whatsappHostmask(phone string) string {
	return "*!*@" + phone + ".whatsapp"
}

// normalizeHostInput accepts a bare host (markus.ynm.hu), a wildcard
// host (*.ynm.hu) or a full hostmask (*!*@markus.ynm.hu,
// nick!user@host) and returns the canonical *!*@host form.
// Phone-like values, *.whatsapp hosts, bare * and malformed hosts
// are rejected so IRC !add can never create a WhatsApp identity or
// a match-everyone hostmask.
func normalizeHostInput(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || strings.ContainsAny(s, " \t,") {
		return "", false
	}
	host := s
	if strings.Contains(s, "@") {
		parts := strings.Split(s, "@")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return "", false
		}
		host = parts[1]
	}
	host = strings.TrimSuffix(host, ".")
	if host == "" || host == "*" || strings.HasSuffix(host, ".whatsapp") {
		return "", false
	}
	// Phone numbers belong to WhatsApp !add, not IRC. A dotted
	// host/IP is not a phone number.
	if !strings.Contains(host, ".") {
		if _, isPhone := normalizePhoneInput(host); isPhone {
			return "", false
		}
	}
	if strings.HasPrefix(host, "+") {
		return "", false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return "", false
	}
	for i, label := range labels {
		if label == "" || len(label) > 63 {
			return "", false
		}
		if label == "*" {
			if i != 0 {
				return "", false
			}
			continue
		}
		if strings.Contains(label, "*") {
			// Partial wildcards only as a leading * in the first
			// label (e.g. *ynm.hu is still rejected below by the
			// character check unless it is exactly "*").
			return "", false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return "", false
			}
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", false
		}
	}
	return "*!*@" + host, true
}

const addUsageWhatsApp = "Használat (csak owner): !add <vip|mod|operator|admin|user> <nick> <telefonszám> | !add del <nick> | !add list"
const addUsageIRC = "Használat (csak owner): !add <vip|mod|operator|admin|user> <nick> <host|hostmask> | !add del <nick> | !add list"

// addUsageFor picks the usage text by transport and requester language:
// phone numbers are WhatsApp-only, host/hostmask is IRC-only.
func addUsageFor(msg YnMIrC.Message) string {
	lang := YnMLang.LangForNick(msg.Nick)
	if strings.EqualFold(msg.Source, "whatsapp") {
		return YnMLang.Pick(lang, addUsageWhatsApp,
			"Utilizare (doar owner): !add <vip|mod|operator|admin|user> <nick> <număr de telefon> | !add del <nick> | !add list",
			"Usage (owner only): !add <vip|mod|operator|admin|user> <nick> <phone number> | !add del <nick> | !add list",
			"Использование (только владелец): !add <vip|mod|operator|admin|user> <ник> <номер телефона> | !add del <ник> | !add list", "Verwendung (nur Owner): !add <vip|mod|operator|admin|user> <nick> <phone number> | !add del <nick> | !add list")
	}
	return YnMLang.Pick(lang, addUsageIRC,
		"Utilizare (doar owner): !add <vip|mod|operator|admin|user> <nick> <host|hostmask> | !add del <nick> | !add list",
		"Usage (owner only): !add <vip|mod|operator|admin|user> <nick> <host|hostmask> | !add del <nick> | !add list",
		"Использование (только владелец): !add <vip|mod|operator|admin|user> <ник> <хост|хостмаска> | !add del <ник> | !add list", "Verwendung (nur Owner): !add <vip|mod|operator|admin|user> <nick> <host|hostmask> | !add del <nick> | !add list")
}

func addPick(msg YnMIrC.Message, hu, ro, en, ru string, de ...string) string {
	return YnMLang.Pick(YnMLang.LangForNick(msg.Nick), hu, ro, en, ru, de...)
}

// isAddCommandText reports an !add command (any prefix char the bot
// accepts). Such commands carry a phone number: never relay them.
func isAddCommandText(text string) bool {
	return commandName(text) == "add" && isCommandText(text)
}

// handleAddCommand runs !add for an IRC or WhatsApp message.
// handled=false means the text is not an !add command.
func (p *Plugin) handleAddCommand(msg YnMIrC.Message) (reply string, handled bool) {
	if !isAddCommandText(msg.Text) {
		return "", false
	}
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	hostmask := msg.Hostmask
	if hostmask == "" {
		hostmask = msg.Sender
	}
	if p.dispatcher == nil ||
		!strings.EqualFold(p.dispatcher.UserRole(msg.Nick, hostmask, msg.Channel), "owner") {
		return addPick(msg, "⛔ !add: csak az owner adhat jogot.", "⛔ !add: doar ownerul poate acorda drepturi.", "⛔ !add: only the owner can grant rights.", "⛔ !add: права может выдавать только владелец.", "⛔ !add: Nur der Owner kann Rechte vergeben."), true
	}
	usage := addUsageFor(msg)
	if len(fields) < 2 {
		return usage, true
	}
	switch strings.ToLower(fields[1]) {
	case "list", "lista":
		if strings.EqualFold(msg.Source, "whatsapp") {
			return p.addListReply(msg), true
		}
		return p.addHostListReply(msg), true
	case "del", "remove", "torol", "töröl":
		if len(fields) != 3 || !validAddNick(fields[2]) {
			return addPick(msg, "Használat: !add del <nick>", "Utilizare: !add del <nick>", "Usage: !add del <nick>", "Использование: !add del <ник>", "Verwendung: !add del <nick>"), true
		}
		if strings.EqualFold(msg.Source, "whatsapp") {
			return p.addDelete(fields[2], msg), true
		}
		return p.addHostDelete(fields[2], msg), true
	}
	if len(fields) != 4 {
		return usage, true
	}
	role, ok := normalizeAddRole(fields[1])
	if !ok {
		if strings.EqualFold(fields[1], "owner") {
			return addPick(msg, "⛔ !add: owner jogot itt nem lehet adni.", "⛔ !add: drepturile de owner nu se pot acorda aici.", "⛔ !add: owner rights cannot be granted here.", "⛔ !add: права владельца здесь выдать нельзя.", "⛔ !add: Owner-Rechte können hier nicht vergeben werden."), true
		}
		return addPick(msg, "⛔ Ismeretlen jog. ", "⛔ Drept necunoscut. ", "⛔ Unknown role. ", "⛔ Неизвестная роль. ", "⛔ Unbekannte Rolle. ") + usage, true
	}
	nick := fields[2]
	if !validAddNick(nick) {
		return addPick(msg, "⛔ Érvénytelen nick.", "⛔ Nick invalid.", "⛔ Invalid nick.", "⛔ Неверный ник.", "⛔ Ungültiger Nick."), true
	}
	if strings.EqualFold(msg.Source, "whatsapp") {
		phone, ok := normalizePhoneInput(fields[3])
		if !ok {
			return addPick(msg, "⛔ Érvénytelen telefonszám (országhívóval add meg, pl. +407...). WhatsAppon telefonszám kell, host nem.", "⛔ Număr de telefon invalid (cu prefix de țară, ex. +407...). Pe WhatsApp trebuie număr de telefon, nu host.", "⛔ Invalid phone number (include country code, e.g. +407...). On WhatsApp a phone number is required, not a host.", "⛔ Неверный номер телефона (с кодом страны, напр. +407...). В WhatsApp нужен номер телефона, а не хост.", "⛔ Ungültige Telefonnummer (mit Ländervorwahl, z. B. +407...). Auf WhatsApp ist eine Telefonnummer erforderlich, kein Host."), true
		}
		return p.addUpsert(nick, phone, role, msg.Nick, msg), true
	}
	// IRC: host/hostmask only, never a phone number.
	host, ok := normalizeHostInput(fields[3])
	if !ok {
		return addPick(msg, "⛔ Érvénytelen host/hostmask (pl. *.ynm.hu vagy *!*@markus.ynm.hu). IRC-n host kell, telefonszám nem.", "⛔ Host/hostmask invalid (ex. *.ynm.hu sau *!*@markus.ynm.hu). Pe IRC trebuie host, nu număr de telefon.", "⛔ Invalid host/hostmask (e.g. *.ynm.hu or *!*@markus.ynm.hu). On IRC a host is required, not a phone number.", "⛔ Неверный хост/хостмаска (напр. *.ynm.hu или *!*@markus.ynm.hu). В IRC нужен хост, а не номер телефона.", "⛔ Ungültiger Host/ungültige Hostmask (z. B. *.ynm.hu oder *!*@markus.ynm.hu). Im IRC ist ein Host erforderlich, keine Telefonnummer."), true
	}
	return p.addHostUpsert(nick, host, role, msg.Nick, msg), true
}

// PhoneForNick returns the WhatsApp phone mapped to nick, if any.
// Private data: callers must gate it (admin/owner only), never log it.
func (p *Plugin) PhoneForNick(nick string) (string, bool) {
	p.cfgMutex.Lock()
	defer p.cfgMutex.Unlock()
	return p.cfg.PhoneForNick(nick)
}

// LinkUser binds a WhatsApp phone number to a YnM account with the
// given role — the panel equivalent of !add. Phone input may carry
// +, spaces or dashes. The number is never logged.
func (p *Plugin) LinkUser(nick, phoneInput, role, addedBy string) error {
	if !validAddNick(nick) {
		return fmt.Errorf("érvénytelen nick")
	}
	// Panel owner may link the owner account itself (role stays
	// owner). !add still cannot grant owner: handleAddCommand
	// rejects the owner word before normalizeAddRole.
	if strings.EqualFold(strings.TrimSpace(role), "owner") {
		role = "owner"
	} else {
		var ok bool
		role, ok = normalizeAddRole(role)
		if !ok {
			return fmt.Errorf("ismeretlen jog (user|vip|mod|operator|admin|owner)")
		}
	}
	phone, ok := normalizePhoneInput(phoneInput)
	if !ok {
		return fmt.Errorf("érvénytelen WhatsApp telefonszám (országhívóval, pl. +407...)")
	}
	_, err := p.upsert(nick, phone, role, addedBy)
	return err
}

// RenameNick follows a panel nick rename in the private WhatsApp
// config (identity account/nick, contacts, nick_to_jid). No link
// for oldNick is a no-op.
func (p *Plugin) RenameNick(oldNick, newNick string) error {
	if strings.EqualFold(oldNick, newNick) {
		return nil
	}
	p.cfgMutex.Lock()
	defer p.cfgMutex.Unlock()
	changed := false
	for phone, id := range p.cfg.Identities {
		if strings.EqualFold(id.Nick, oldNick) || strings.EqualFold(id.Account, oldNick) {
			id.Nick = newNick
			id.Account = newNick
			p.cfg.Identities[phone] = id
			p.cfg.Contacts[phone] = newNick
			changed = true
		}
	}
	for mappedNick, jid := range p.cfg.NickToJID {
		if strings.EqualFold(mappedNick, oldNick) {
			delete(p.cfg.NickToJID, mappedNick)
			p.cfg.NickToJID[newNick] = jid
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return p.saveConfigLocked()
}

// UnlinkUser removes the WhatsApp binding of nick — panel !add del.
func (p *Plugin) UnlinkUser(nick string) error {
	return p.deleteLink(nick)
}

func (p *Plugin) addUpsert(nick, phone, role, addedBy string, msg YnMIrC.Message) string {
	lang := YnMLang.LangForNick(msg.Nick)
	prevRole, err := p.upsert(nick, phone, role, addedBy)
	if err != nil {
		return "⛔ !add: " + err.Error()
	}
	if prevRole != "" && !strings.EqualFold(prevRole, role) {
		return fmt.Sprintf(YnMLang.Pick(lang,
			"✅ %s mentve: %s → %s jog. WhatsAppon a telefonszáma alapján ismeri fel a bot.",
			"✅ %s salvat: drepturi %s → %s. Pe WhatsApp botul îl recunoaște după numărul de telefon.",
			"✅ %s saved: %s → %s rights. On WhatsApp the bot recognises them by phone number.",
			"✅ %s сохранён: права %s → %s. В WhatsApp бот узнаёт его по номеру телефона.", "✅ %s gespeichert: %s → %s-Rechte. Auf WhatsApp erkennt der Bot die Person an der Telefonnummer."),
			nick, roleDisplayNameLang(lang, strings.ToLower(prevRole)), roleDisplayNameLang(lang, role))
	}
	return fmt.Sprintf(YnMLang.Pick(lang,
		"✅ %s mentve: %s jog. WhatsAppon a telefonszáma alapján ismeri fel a bot.",
		"✅ %s salvat: drepturi %s. Pe WhatsApp botul îl recunoaște după numărul de telefon.",
		"✅ %s saved: %s rights. On WhatsApp the bot recognises them by phone number.",
		"✅ %s сохранён: права %s. В WhatsApp бот узнаёт его по номеру телефона.", "✅ %s gespeichert: %s-Rechte. Auf WhatsApp erkennt der Bot die Person an der Telefonnummer."),
		nick, roleDisplayNameLang(lang, role))
}

// addHostUpsert is the IRC form: role + hostmask into the bot DB,
// WhatsApp identity (if any) untouched.
func (p *Plugin) addHostUpsert(nick, hostmask, role, addedBy string, msg YnMIrC.Message) string {
	lang := YnMLang.LangForNick(msg.Nick)
	prevRole, err := p.dispatcher.UpsertHostUser(nick, hostmask, role, addedBy)
	if err != nil {
		return "⛔ !add: " + err.Error()
	}
	if prevRole != "" && !strings.EqualFold(prevRole, role) {
		return fmt.Sprintf(YnMLang.Pick(lang,
			"✅ %s mentve: %s → %s jog, host: %s. IRC-n nick+host alapján ismeri fel a bot.",
			"✅ %s salvat: drepturi %s → %s, host: %s. Pe IRC botul îl recunoaște după nick+host.",
			"✅ %s saved: %s → %s rights, host: %s. On IRC the bot recognises them by nick+host.",
			"✅ %s сохранён: права %s → %s, хост: %s. В IRC бот узнаёт его по нику и хосту.", "✅ %s gespeichert: %s → %s-Rechte, Host: %s. Im IRC erkennt der Bot die Person an Nick+Host."),
			nick, roleDisplayNameLang(lang, strings.ToLower(prevRole)), roleDisplayNameLang(lang, role), hostmask)
	}
	return fmt.Sprintf(YnMLang.Pick(lang,
		"✅ %s mentve: %s jog, host: %s. IRC-n nick+host alapján ismeri fel a bot.",
		"✅ %s salvat: drepturi %s, host: %s. Pe IRC botul îl recunoaște după nick+host.",
		"✅ %s saved: %s rights, host: %s. On IRC the bot recognises them by nick+host.",
		"✅ %s сохранён: права %s, хост: %s. В IRC бот узнаёт его по нику и хосту.", "✅ %s gespeichert: %s-Rechte, Host: %s. Im IRC erkennt der Bot die Person an Nick+Host."),
		nick, roleDisplayNameLang(lang, role), hostmask)
}

func (p *Plugin) addHostDelete(nick string, msg YnMIrC.Message) string {
	removed, err := p.dispatcher.RemoveHostUser(nick)
	if err != nil {
		return "⛔ !add del: " + err.Error()
	}
	if len(removed) == 0 {
		return "⛔ !add del: " + nick + addPick(msg, " nincs IRC hosthoz kötve.", " nu este legat de un host IRC.", " is not linked to an IRC host.", " не привязан к IRC-хосту.", " ist mit keinem IRC-Host verknüpft.")
	}
	return "✅ " + nick + addPick(msg, " IRC hostja (", " hostul IRC (", " IRC host (", " IRC-хост (", " IRC-Host (") + strings.Join(removed, ", ") + addPick(msg, ") törölve.", ") a fost șters.", ") deleted.", ") удалён.", ") gelöscht.")
}

func (p *Plugin) addHostListReply(msg YnMIrC.Message) string {
	users, err := p.dispatcher.ListHostUsers()
	if err != nil {
		return "⛔ !add list: " + err.Error()
	}
	if len(users) == 0 {
		return addPick(msg, "🖥️ Nincs IRC hosthoz kötött felhasználó. ", "🖥️ Nu există utilizatori legați de host IRC. ", "🖥️ No users linked to an IRC host. ", "🖥️ Нет пользователей, привязанных к IRC-хосту. ", "🖥️ Keine Benutzer mit einem IRC-Host verknüpft. ") + addUsageFor(msg)
	}
	var b strings.Builder
	b.WriteString(addPick(msg, "🖥️ IRC felhasználók (host alapján):", "🖥️ Utilizatori IRC (după host):", "🖥️ IRC users (by host):", "🖥️ Пользователи IRC (по хосту):", "🖥️ IRC-Benutzer (nach Host):"))
	for _, u := range users {
		b.WriteString("\n• " + u.Nick + " — " + roleDisplayNameLang(YnMLang.LangForNick(msg.Nick), strings.ToLower(u.Role)) + " — " + strings.Join(u.Hostmasks, ", "))
	}
	return b.String()
}

func (p *Plugin) upsert(nick, phone, role, addedBy string) (string, error) {
	p.cfgMutex.Lock()
	defer p.cfgMutex.Unlock()

	hostmask := whatsappHostmask(phone)
	prevRole, err := p.dispatcher.UpsertWhatsAppUser(nick, hostmask, role, addedBy)
	if err != nil {
		return "", err
	}
	// One phone -> one nick, one nick -> one phone: drop stale links.
	for otherPhone, id := range p.cfg.Identities {
		if otherPhone != phone && (strings.EqualFold(id.Nick, nick) || strings.EqualFold(id.Account, nick)) {
			delete(p.cfg.Identities, otherPhone)
			delete(p.cfg.Contacts, otherPhone)
		}
	}
	for mappedNick, jid := range p.cfg.NickToJID {
		if strings.EqualFold(mappedNick, nick) && extractPhoneNumber(jid) != phone {
			delete(p.cfg.NickToJID, mappedNick)
		}
	}
	p.cfg.Identities[phone] = Identity{Account: nick, Nick: nick, Hostmask: hostmask}
	p.cfg.Contacts[phone] = nick
	p.cfg.NickToJID[nick] = phone + "@s.whatsapp.net"
	if err := p.saveConfigLocked(); err != nil {
		return prevRole, fmt.Errorf("%s joga mentve (%s), de a WhatsApp config mentése hibázott: %w",
			nick, roleDisplayName(role), err)
	}
	return prevRole, nil
}

func (p *Plugin) addDelete(nick string, msg YnMIrC.Message) string {
	if err := p.deleteLink(nick); err != nil {
		return "⛔ !add del: " + err.Error()
	}
	return "✅ " + nick + addPick(msg, " WhatsApp kötése és joga törölve (sima user, nincs joga).", " legătura WhatsApp și drepturile au fost șterse (utilizator simplu, fără drepturi).", " WhatsApp link and rights deleted (plain user, no rights).", " привязка WhatsApp и права удалены (обычный пользователь, без прав).", " WhatsApp-Verknüpfung und Rechte gelöscht (normaler Benutzer, keine Rechte).")
}

func (p *Plugin) deleteLink(nick string) error {
	p.cfgMutex.Lock()
	defer p.cfgMutex.Unlock()

	phone, found := p.cfg.PhoneForNick(nick)
	if !found {
		return fmt.Errorf("%s nincs WhatsApp számhoz kötve", nick)
	}
	if err := p.dispatcher.RemoveWhatsAppUser(nick, whatsappHostmask(phone)); err != nil {
		return err
	}
	delete(p.cfg.Identities, phone)
	delete(p.cfg.Contacts, phone)
	for mappedNick, jid := range p.cfg.NickToJID {
		if strings.EqualFold(mappedNick, nick) || extractPhoneNumber(jid) == phone {
			delete(p.cfg.NickToJID, mappedNick)
		}
	}
	if err := p.saveConfigLocked(); err != nil {
		return fmt.Errorf("%s joga törölve, de a WhatsApp config mentése hibázott: %w", nick, err)
	}
	return nil
}

func (p *Plugin) addListReply(msg YnMIrC.Message) string {
	p.cfgMutex.Lock()
	defer p.cfgMutex.Unlock()
	if len(p.cfg.Identities) == 0 {
		return addPick(msg, "📱 Nincs WhatsApp számhoz kötött felhasználó. ", "📱 Nu există utilizatori legați de număr WhatsApp. ", "📱 No users linked to a WhatsApp number. ", "📱 Нет пользователей, привязанных к номеру WhatsApp. ", "📱 Keine Benutzer mit einer WhatsApp-Nummer verknüpft. ") + addUsageFor(msg)
	}
	nicks := make([]string, 0, len(p.cfg.Identities))
	seen := map[string]bool{}
	for _, id := range p.cfg.Identities {
		name := id.Nick
		if name == "" {
			name = id.Account
		}
		if name != "" && !seen[strings.ToLower(name)] {
			seen[strings.ToLower(name)] = true
			nicks = append(nicks, name)
		}
	}
	sort.Strings(nicks)
	var b strings.Builder
	b.WriteString(addPick(msg, "📱 WhatsApp felhasználók (telefonszám alapján):", "📱 Utilizatori WhatsApp (după număr de telefon):", "📱 WhatsApp users (by phone number):", "📱 Пользователи WhatsApp (по номеру телефона):", "📱 WhatsApp-Benutzer (nach Telefonnummer):"))
	for _, nick := range nicks {
		role := "user"
		if phone, ok := p.cfg.PhoneForNick(nick); ok && p.dispatcher != nil {
			if r := p.dispatcher.UserRole(nick, whatsappHostmask(phone), ""); r != "" {
				role = strings.ToLower(r)
			}
		}
		b.WriteString("\n• " + nick + " — " + roleDisplayNameLang(YnMLang.LangForNick(msg.Nick), role))
	}
	return b.String()
}

// saveConfigLocked rewrites the private config preserving everything
// except the contacts/identities/nick_to_jid maps, which are rebuilt
// from memory. Atomic (temp + rename), mode 0600, with a .bak copy.
// Caller holds cfgMutex.
func (p *Plugin) saveConfigLocked() error {
	path := p.cfgPath
	if path == "" {
		path = DefaultConfigPath
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("config parse: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("config: nem mapping gyökér")
	}
	root := doc.Content[0]
	setMappingValue(root, "contacts", stringMapNode(p.cfg.Contacts))
	setMappingValue(root, "identities", identitiesNode(p.cfg.Identities))
	setMappingValue(root, "nick_to_jid", stringMapNode(p.cfg.NickToJID))
	setMappingValue(root, "group_channels", stringMapNode(p.cfg.GroupChannels))
	setMappingValue(root, "group_relay_directions", stringMapNode(p.cfg.GroupRelayDirections))
	setPuppetChannels(root, p.cfg.Puppets.Channels)
	setPuppetAutoFields(root, p.cfg.Puppets)
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	// Backup of the previous private config (0600, same directory).
	_ = os.WriteFile(path+".bak", data, 0o600)
	_ = os.Chmod(path+".bak", 0o600)
	tmp := filepath.Join(filepath.Dir(path), ".whatsapp.yaml.tmp")
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func setMappingValue(root *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content[i+1] = value
			return
		}
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func stringMapNode(m map[string]string) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		node.Content = append(node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k, Style: yaml.DoubleQuotedStyle},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: m[k], Style: yaml.DoubleQuotedStyle})
	}
	return node
}

func identitiesNode(m map[string]Identity) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		id := m[k]
		inner := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, kv := range [][2]string{
			{"account", id.Account}, {"nick", id.Nick}, {"hostmask", id.Hostmask},
		} {
			inner.Content = append(inner.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: kv[0]},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: kv[1], Style: yaml.DoubleQuotedStyle})
		}
		node.Content = append(node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k, Style: yaml.DoubleQuotedStyle},
			inner)
	}
	return node
}

// relayPrefix is the fallback IRC-side sender tag for a WhatsApp
// message when no puppet can speak for the user: only the nick,
// "[<nick>]". Phone number, JID and role label must never appear
// in an IRC channel (Márkus, 2026-12-30).
func (p *Plugin) relayPrefix(channel, senderPhone, displayName string) string {
	nick, _, _ := p.identityFor(senderPhone)
	if displayName != "" {
		nick = displayName
	}
	if nick == "" {
		nick = "WhatsApp"
	}
	return "[" + nick + "]"
}

// setPuppetChannels writes puppets.channels preserving the rest of
// the puppets section (enabled/server/allowlist stay as configured).
func setPuppetChannels(root *yaml.Node, channels map[string]bool) {
	var puppets *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "puppets" {
			puppets = root.Content[i+1]
			break
		}
	}
	if puppets == nil || puppets.Kind != yaml.MappingNode {
		puppets = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMappingValue(root, "puppets", puppets)
	}
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	keys := make([]string, 0, len(channels))
	for k := range channels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := "false"
		if channels[k] {
			v = "true"
		}
		node.Content = append(node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: v})
	}
	setMappingValue(puppets, "channels", node)
}

// setPuppetAutoFields persists auto_connect/persistent (panel switch)
// inside the puppets section, preserving server/allowlist/secrets.
func setPuppetAutoFields(root *yaml.Node, cfg PuppetConfig) {
	var puppets *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "puppets" {
			puppets = root.Content[i+1]
			break
		}
	}
	if puppets == nil || puppets.Kind != yaml.MappingNode {
		return
	}
	boolNode := func(v bool) *yaml.Node {
		if v {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}
	}
	setMappingValue(puppets, "auto_connect", boolNode(cfg.autoConnect()))
	setMappingValue(puppets, "persistent", boolNode(cfg.persistent()))
}
