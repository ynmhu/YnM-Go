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

func (p billPermissions) String() string {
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
		return "nincs"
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
func (p *SzamlaPlugin) billCanonicalUser(raw string) (string, int, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "@")
	if raw == "" {
		return "", 0, fmt.Errorf("hiányzik a felhasználónév")
	}
	if p.admin == nil || p.admin.Db == nil {
		return raw, 1, nil
	}
	info, err := p.admin.Db.GetUserInfoByNick(raw)
	if err != nil || info == nil {
		return "", 0, fmt.Errorf("%s nem regisztrált YnM felhasználó", raw)
	}
	role, _ := p.admin.Db.GetUserRoleInChannel(info.Nick, info.Hostmask, "")
	level := billRoleLevel(role)
	if level < 1 {
		return "", 0, fmt.Errorf("%s-nek előbb bot jogot kell adni (VIP/op/mod/admin), utána kaphat számla ACL jogot", info.Nick)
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

func parseBillPermissions(raw string) (billPermissions, error) {
	var perms billPermissions
	parts := strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool {
		return r == ',' || r == '+' || r == '|' || r == ' '
	})
	if len(parts) == 0 {
		return perms, fmt.Errorf("hiányzik a jog (view,edit,add,delete,pay vagy mind)")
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
			return perms, fmt.Errorf("ismeretlen jog: %s (view,edit,add,delete,pay,mind)", part)
		}
	}
	// Aki bármit csinálhat a számlákkal, látnia is kell őket.
	if perms.Edit || perms.Add || perms.Delete || perms.Pay {
		perms.View = true
	}
	return perms, nil
}

const billACLHelp = "🔐 Számla ACL: !szamla acl add <nick> view,pay | !szamla acl lista | !szamla acl torol <nick> | !szamla acl enyem | megosztott tár: !számlák @tulajdonos | !szamla @tulajdonos lista | !kesz @tulajdonos viz. Jogok: view,edit,add,delete,pay,mind."

// handleBillACL a !szamla acl ... parancsokat kezeli. A fields az
// "acl" utáni szavak. ACL-t csak a tár tulajdonosa (és a bot owner)
// kezelhet; admin más tárához nem adhat jogot magának sem.
func (p *SzamlaPlugin) handleBillACL(actor string, actorLevel int, fields []string) string {
	if len(fields) == 0 {
		return billACLHelp
	}
	sub := foldHU(fields[0])
	rest := fields[1:]

	if sub == "enyem" || sub == "sajat" || sub == "nekem" {
		rows, err := p.db.Query(`SELECT owner_account, can_view, can_edit, can_add, can_delete, can_pay
			FROM bill_acl WHERE user_account=? COLLATE NOCASE ORDER BY owner_account`, actor)
		if err != nil {
			return "🧾 Lekérdezési hiba: " + err.Error()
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
			lines = append(lines, fmt.Sprintf("🔐 @%s számlái: %s", owner, perms.String()))
		}
		if len(lines) == 0 {
			return "🔐 Nincs megosztott számlatárhoz jogod. Saját tár: !számlák"
		}
		return strings.Join(append([]string{"🔐 Megosztott számlatárak, amikhez jogod van:"}, lines...), "\n")
	}

	// Opcionális @tulajdonos jelölés (bot owner más tárát is kezelheti).
	workspace := actor
	if len(rest) > 0 && strings.HasPrefix(rest[0], "@") {
		owner, _, err := p.billCanonicalUser(rest[0])
		if err != nil {
			return "🧾 " + err.Error()
		}
		workspace = owner
		rest = rest[1:]
	}
	if !p.billPermissionsFor(actor, actorLevel, workspace).Manage {
		return "⛔ Számla ACL-t csak a számlatár tulajdonosa kezelhet."
	}

	switch sub {
	case "lista", "list":
		rows, err := p.db.Query(`SELECT user_account, can_view, can_edit, can_add, can_delete, can_pay, granted_by
			FROM bill_acl WHERE owner_account=? COLLATE NOCASE ORDER BY user_account`, workspace)
		if err != nil {
			return "🧾 Lekérdezési hiba: " + err.Error()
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
			lines = append(lines, fmt.Sprintf("🔐 %s: %s (adta: %s)", user, perms.String(), grantedBy))
		}
		if len(lines) == 0 {
			return fmt.Sprintf("🔐 @%s számlatárához még senkinek nincs ACL joga. Adás: !szamla acl add <nick> view,pay", workspace)
		}
		sort.Strings(lines)
		return strings.Join(append([]string{fmt.Sprintf("🔐 @%s számla ACL:", workspace)}, lines...), "\n")
	case "add", "set", "hozzaad", "jog":
		if len(rest) < 2 {
			return "🧾 Használat: !szamla acl add <nick> <view,edit,add,delete,pay|mind>"
		}
		target, _, err := p.billCanonicalUser(rest[0])
		if err != nil {
			return "🧾 " + err.Error()
		}
		if strings.EqualFold(target, workspace) {
			return "🧾 A tár tulajdonosának alapból teljes joga van, ACL nem kell."
		}
		perms, err := parseBillPermissions(strings.Join(rest[1:], ","))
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
			return "🧾 Mentési hiba: " + err.Error()
		}
		return fmt.Sprintf("🔐 %s jogot kapott @%s számláihoz: %s. Elérés: !számlák @%s", target, workspace, perms.String(), workspace)
	case "del", "delete", "torol", "remove", "levesz":
		if len(rest) < 1 {
			return "🧾 Használat: !szamla acl torol <nick>"
		}
		target := strings.TrimPrefix(rest[0], "@")
		res, err := p.db.Exec(`DELETE FROM bill_acl
			WHERE owner_account=? COLLATE NOCASE AND user_account=? COLLATE NOCASE`, workspace, target)
		if err != nil {
			return "🧾 Műveleti hiba: " + err.Error()
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Sprintf("🔐 %s-nek nincs ACL joga @%s számláihoz.", target, workspace)
		}
		return fmt.Sprintf("🔐 %s számla ACL joga levéve @%s táráról.", target, workspace)
	case "segitseg", "help":
		return billACLHelp
	default:
		return billACLHelp
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
