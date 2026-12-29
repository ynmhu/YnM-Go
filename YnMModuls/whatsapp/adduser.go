package whatsapp

// Owner-only WhatsApp user management from chat:
//
//	!add <jog> <nick> <telefonszám>   e.g. !add vip Arni +407...
//	!add del <nick>                    unlink + drop rights
//	!add list                          mapped nicks + roles (no numbers)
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

const addUsage = "Használat (csak owner): !add <vip|mod|operator|admin|user> <nick> <telefonszám> | !add del <nick> | !add list"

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
		return "⛔ !add: csak az owner adhat jogot.", true
	}
	if len(fields) < 2 {
		return addUsage, true
	}
	switch strings.ToLower(fields[1]) {
	case "list", "lista":
		return p.addListReply(), true
	case "del", "remove", "torol", "töröl":
		if len(fields) != 3 || !validAddNick(fields[2]) {
			return "Használat: !add del <nick>", true
		}
		return p.addDelete(fields[2]), true
	}
	if len(fields) != 4 {
		return addUsage, true
	}
	role, ok := normalizeAddRole(fields[1])
	if !ok {
		if strings.EqualFold(fields[1], "owner") {
			return "⛔ !add: owner jogot itt nem lehet adni.", true
		}
		return "⛔ Ismeretlen jog. " + addUsage, true
	}
	nick := fields[2]
	if !validAddNick(nick) {
		return "⛔ Érvénytelen nick.", true
	}
	phone, ok := normalizePhoneInput(fields[3])
	if !ok {
		return "⛔ Érvénytelen telefonszám (országhívóval add meg, pl. +407...).", true
	}
	return p.addUpsert(nick, phone, role, msg.Nick), true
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

func (p *Plugin) addUpsert(nick, phone, role, addedBy string) string {
	prevRole, err := p.upsert(nick, phone, role, addedBy)
	if err != nil {
		return "⛔ !add: " + err.Error()
	}
	if prevRole != "" && !strings.EqualFold(prevRole, role) {
		return fmt.Sprintf("✅ %s mentve: %s → %s jog. WhatsAppon a telefonszáma alapján ismeri fel a bot.",
			nick, roleDisplayName(strings.ToLower(prevRole)), roleDisplayName(role))
	}
	return fmt.Sprintf("✅ %s mentve: %s jog. WhatsAppon a telefonszáma alapján ismeri fel a bot.",
		nick, roleDisplayName(role))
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

func (p *Plugin) addDelete(nick string) string {
	if err := p.deleteLink(nick); err != nil {
		return "⛔ !add del: " + err.Error()
	}
	return "✅ " + nick + " WhatsApp kötése és joga törölve (sima user, nincs joga)."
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

func (p *Plugin) addListReply() string {
	p.cfgMutex.Lock()
	defer p.cfgMutex.Unlock()
	if len(p.cfg.Identities) == 0 {
		return "📱 Nincs WhatsApp számhoz kötött felhasználó. " + addUsage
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
	b.WriteString("📱 WhatsApp felhasználók (telefonszám alapján):")
	for _, nick := range nicks {
		role := "user"
		if phone, ok := p.cfg.PhoneForNick(nick); ok && p.dispatcher != nil {
			if r := p.dispatcher.UserRole(nick, whatsappHostmask(phone), ""); r != "" {
				role = strings.ToLower(r)
			}
		}
		b.WriteString("\n• " + nick + " — " + roleDisplayName(role))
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

// relayPrefix is the IRC-side sender tag for a WhatsApp message:
// [whatsapp][+<phone>][<role>][<nick>] — plus the group label for
// the Magyar group when its real name carries the site name, e.g.
// [whatsapp][www.ynm.hu][+<phone>][mod][Iza]. The owner asked for
// the phone number to show on IRC.
func (p *Plugin) relayPrefix(channel, senderPhone, displayName string) string {
	role := "user"
	nick, _, hostmask := p.identityFor(senderPhone)
	if displayName != "" {
		nick = displayName
	}
	if p.dispatcher != nil {
		if r := p.dispatcher.UserRole(nick, hostmask, channel); r != "" {
			role = strings.ToLower(r)
		}
	}
	prefix := "[whatsapp]"
	if label := p.groupLabel(channel); label != "" {
		prefix += "[" + label + "]"
	}
	if senderPhone != "" {
		prefix += "[+" + senderPhone + "]"
	}
	prefix += "[" + role + "][" + nick + "]"
	return prefix
}

// groupLabel returns "www.ynm.hu" for the Magyar WhatsApp group when
// its real group name mentions the site; otherwise "".
func (p *Plugin) groupLabel(channel string) string {
	if !strings.EqualFold(channel, "#Magyar") {
		return ""
	}
	if name, mapped := p.mappedGroupName(channel); mapped &&
		strings.Contains(strings.ToLower(name), "ynm.hu") {
		return "www.ynm.hu"
	}
	return ""
}
