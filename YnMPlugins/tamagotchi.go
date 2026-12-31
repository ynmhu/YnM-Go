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

// Tamagotchi plugin (Márkus, 2026-12-31): robot "YnM & Muse"
// szobánként aktiválható (panel: plugin kapcsoló + Rooms/Edit,
// alapból ki; www.ynm.hu csoport = #Magyar bekapcsolva indul).
//
// Gondozás (Márkus szabályai):
//   - beszélgetés a szobában = játék vele (aki többet ír, többet
//     játszott vele a rangsorban)
//   - !kell filmkérés = itatás (aki !kell-t ír, itatta)
//   - film/download finish = etetés; ha nem !kell-kért film,
//     vicces üzenet: a robot RAM-ot zabált a rendszerből
//   - !clear = takarítás (robot + helye), takarító rangsorral
//   - !etet/!itat/!jatszik/!altat/!simogat névre szóló: a szobában
//     író regisztrált nickjére jegyzi (pl. Betti !etet = Betti
//     etette); vendégek összevontan "vendégek"
//   - állapot: jóllakottság, szomjúság, energia, boldogság,
//     egészség, tisztaság; éjszaka alszik/töltődik, elhanyagolva
//     beteg lesz (nem hal meg), simogatás gyógyítja
//   - infó (éhes, kor, állapot) napi max 3 alkalommal szobánként (08/13/19),
//     szintlépés/születésnap bejelentés is ebbe a limitbe számít
//   - spam limit napi keretekkel; bot/puppet üzenet nem számít

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	owner "git.ynm.hu/markus/YnM-Go/YnMAdmin"
	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/YnMDebug"
	"git.ynm.hu/markus/YnM-Go/YnMIrC"
	"git.ynm.hu/markus/YnM-Go/internal/tamasys"

	_ "github.com/mattn/go-sqlite3"
)

const tamagotchiName = "YnM & Muse"

// Download-finish hook: a Transmission plugin hívja, amikor egy
// letöltés kész (felnőtt tartalomra soha nem hívja).
var (
	downloadDoneMu    sync.RWMutex
	downloadDoneHooks []func(title string)
)

func RegisterDownloadDoneHook(fn func(title string)) {
	downloadDoneMu.Lock()
	defer downloadDoneMu.Unlock()
	downloadDoneHooks = append(downloadDoneHooks, fn)
}

func FireDownloadDone(title string) {
	downloadDoneMu.RLock()
	hooks := append([]func(string){}, downloadDoneHooks...)
	downloadDoneMu.RUnlock()
	for _, fn := range hooks {
		fn(title)
	}
}

type TamagotchiPlugin struct {
	bot   *YnMIrC.Client
	admin *owner.YnmAdminPlugin
	db    *YnMDb.AdminDB

	mu       sync.Mutex
	lastChat map[string]time.Time
	lastAuto map[string]time.Time
	stopOnce sync.Once
	stop     chan struct{}
}

func NewTamagotchiPlugin(bot *YnMIrC.Client, admin *owner.YnmAdminPlugin) *TamagotchiPlugin {
	p := &TamagotchiPlugin{
		bot: bot, admin: admin,
		lastChat: map[string]time.Time{}, lastAuto: map[string]time.Time{},
		stop: make(chan struct{}),
	}
	if admin != nil {
		p.db = admin.Db
	}
	RegisterDownloadDoneHook(p.onDownloadDone)
	if bot != nil {
		bot.RegisterOutgoingHook(p.onBotOutgoing)
	}
	return p
}

func (p *TamagotchiPlugin) Start() {
	if p.db != nil {
		_, _ = p.db.TamagotchiGet("#magyar") // séma + robot megszületik
	}
	go p.announceLoop()
}

func (p *TamagotchiPlugin) Stop() {
	p.stopOnce.Do(func() { close(p.stop) })
}

func (p *TamagotchiPlugin) OnTick() []YnMIrC.Message { return nil }

// ---------- állapot / növekedés ----------

func tamaStageName(nick, stage string) string {
	if nick == "hu" {
		hu := map[string]string{"egg": "tojás", "baby": "bébi", "kid": "gyerek", "adult": "felnőtt", "legend": "legenda"}[stage]
		return hu
	}
	switch stage {
	case "egg":
		return ynmPick(nick, "tojás", "ou", "egg", "яйцо", "Ei")
	case "baby":
		return ynmPick(nick, "bébi", "bebeluș", "baby", "малыш", "Baby")
	case "kid":
		return ynmPick(nick, "gyerek", "copil", "kid", "ребёнок", "Kind")
	case "adult":
		return ynmPick(nick, "felnőtt", "adult", "adult", "взрослый", "erwachsen")
	default:
		return ynmPick(nick, "legenda", "legendă", "legend", "легенда", "Legende")
	}
}

// tamaPick: #Magyar szobában mindig magyarul ír a bot (Márkus,
// 2026-12-31), más szobában a kérő !lang nyelve dönt.
func tamaPick(channel, nick, hu, ro, en, ru string, de ...string) string {
	if strings.EqualFold(channel, "#magyar") {
		return hu
	}
	return ynmPick(nick, hu, ro, en, ru, de...)
}

func tamaStageNick(channel, nick string) string {
	if strings.EqualFold(channel, "#magyar") {
		return "hu"
	}
	return nick
}

// ---------- identitás ----------

// tamaWho: regisztrált nick névvel, vendég összevontan.
// whoKey csak anti-spam számlálóhoz (hash, telefonszám sosem tárolódik).
func tamaWho(msg YnMIrC.Message) (who, whoKey string) {
	if msg.Account != "" {
		return msg.Account, "acc:" + strings.ToLower(msg.Account)
	}
	raw := msg.SourceID
	if raw == "" {
		raw = msg.Hostmask
	}
	if raw == "" {
		raw = msg.Sender
	}
	sum := sha256.Sum256([]byte(raw))
	return "vendégek", "guest:" + hex.EncodeToString(sum[:8])
}

func (p *TamagotchiPlugin) channelActive(channel string) bool {
	if p.db == nil {
		return false
	}
	active, ok, err := p.db.ChannelPluginActive("enable_tamagotchi", channel)
	return err == nil && ok && active
}

func tamaIsChannel(ch string) bool {
	return strings.HasPrefix(ch, "#") || strings.HasPrefix(ch, "&")
}

// care applies one care action with daily anti-spam cap. Returns
// (applied, levelUp). who is display name (nick or "vendégek").
func (p *TamagotchiPlugin) care(channel, who, whoKey, action string, dailyLimit int, apply func(pet *YnMDb.TamagotchiPet)) (bool, bool) {
	if p.db == nil || !tamaIsChannel(channel) {
		return false, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ok, err := p.db.TamagotchiDailyInc(channel, whoKey, action, dailyLimit)
	if err != nil || !ok {
		return false, false
	}
	pet, err := p.db.TamagotchiGet(channel)
	if err != nil || pet.Deleted {
		return false, false
	}
	now := time.Now()
	YnMDb.TamaDecay(pet, now)
	before := YnMDb.TamaLevel(pet.XP)
	apply(pet)
	pet.Satiety = YnMDb.TamaClamp(pet.Satiety)
	pet.Thirst = YnMDb.TamaClamp(pet.Thirst)
	pet.Energy = YnMDb.TamaClamp(pet.Energy)
	pet.Happiness = YnMDb.TamaClamp(pet.Happiness)
	pet.Health = YnMDb.TamaClamp(pet.Health)
	pet.Clean = YnMDb.TamaClamp(pet.Clean)
	pet.CareCount++
	if err := p.db.TamagotchiSave(pet); err != nil {
		return false, false
	}
	_ = p.db.TamagotchiLogCare(channel, who, action)
	return true, YnMDb.TamaLevel(pet.XP) > before
}

func (p *TamagotchiPlugin) maybeAnnounceLevelUp(channel string, pet *YnMDb.TamagotchiPet) {
	if p.db == nil || p.bot == nil {
		return
	}
	ok, err := p.db.TamagotchiAnnounceInc(channel, 3)
	if err != nil || !ok {
		return
	}
	p.bot.SendMessage(channel, fmt.Sprintf(
		"🤖🎉 %s szintet lépett: %d. szint (%s)! Köszönjük a gondozást! https://ynm-go.ynm.hu/tamagotchi",
		tamagotchiName, YnMDb.TamaLevel(pet.XP), tamaStageName("", YnMDb.TamaStageForPet(pet, time.Now()))))
	YnMDebug.Logf("[Tamagotchi] %s szintlépés: %d (%s)", channel, YnMDb.TamaLevel(pet.XP), YnMDb.TamaStageForPet(pet, time.Now()))
}

func (p *TamagotchiPlugin) afterCare(channel string, levelUp bool) {
	if !levelUp || p.db == nil {
		return
	}
	if pet, err := p.db.TamagotchiGet(channel); err == nil {
		YnMDb.TamaDecay(pet, time.Now())
		p.maybeAnnounceLevelUp(channel, pet)
	}
}

// ---------- események ----------

func (p *TamagotchiPlugin) onChat(msg YnMIrC.Message) {
	// Beszélgetés = játék vele. Bot/puppet nem számít embernek
	// (puppet üzenetet a dispatch már eldobja, itt is védjük).
	if msg.Replay || !tamaIsChannel(msg.Channel) || msg.Command != "PRIVMSG" {
		return
	}
	if YnMIrC.IsPuppetSender(msg.Sender) || YnMIrC.IsPuppetSender(msg.Hostmask) {
		return
	}
	if p.bot != nil && strings.EqualFold(ynmMsgNick(msg), p.bot.GetNick()) {
		return
	}
	if len([]rune(strings.TrimSpace(msg.Text))) < 2 {
		return
	}
	if !p.channelActive(msg.Channel) {
		return
	}
	who, whoKey := tamaWho(msg)
	// Anti-spam: emberenként 2 percenként számít, napi kerettel.
	p.mu.Lock()
	last := p.lastChat[msg.Channel+"|"+whoKey]
	if time.Since(last) < 2*time.Minute {
		p.mu.Unlock()
		return
	}
	p.lastChat[msg.Channel+"|"+whoKey] = time.Now()
	p.mu.Unlock()
	_, levelUp := p.care(msg.Channel, who, whoKey, "play", 30, func(pet *YnMDb.TamagotchiPet) {
		pet.Happiness += 2
		pet.Energy -= 0.5
		pet.Clean -= 0.3
		pet.XP += 1
	})
	p.afterCare(msg.Channel, levelUp)
}

func (p *TamagotchiPlugin) onKell(msg YnMIrC.Message) {
	// !kell = itatás, a kérő nickjére jegyezve.
	if !tamaIsChannel(msg.Channel) || !p.channelActive(msg.Channel) {
		return
	}
	who, whoKey := tamaWho(msg)
	_, levelUp := p.care(msg.Channel, who, whoKey, "water", 10, func(pet *YnMDb.TamagotchiPet) {
		pet.Thirst += 18
		pet.Happiness += 2
		pet.XP += 4
	})
	p.afterCare(msg.Channel, levelUp)
}

func (p *TamagotchiPlugin) onClear(msg YnMIrC.Message) {
	// !clear = takarítás: robot + helye tiszta, takarító rangsorral.
	if !tamaIsChannel(msg.Channel) || !p.channelActive(msg.Channel) {
		return
	}
	who, whoKey := tamaWho(msg)
	applied, levelUp := p.care(msg.Channel, who, whoKey, "clean", 5, func(pet *YnMDb.TamagotchiPet) {
		pet.Clean += 45
		pet.Health += 4
		pet.Happiness += 3
		pet.XP += 3
	})
	if applied && p.bot != nil && msg.Source != "whatsapp" {
		// WhatsAppon a !clear saját üzenete megy, IRC-n jelezzük.
		p.bot.SendMessage(msg.Channel, fmt.Sprintf("🤖🧹 %s kitakarította %s helyét, a robot ragyog!", who, tamagotchiName))
	}
	p.afterCare(msg.Channel, levelUp)
}

func (p *TamagotchiPlugin) onLearn(msg YnMIrC.Message) {
	if !tamaIsChannel(msg.Channel) || !p.channelActive(msg.Channel) {
		return
	}
	who, whoKey := tamaWho(msg)
	_, levelUp := p.care(msg.Channel, who, whoKey, "learn", 10, func(pet *YnMDb.TamagotchiPet) {
		pet.Happiness += 3
		pet.XP += 3
	})
	p.afterCare(msg.Channel, levelUp)
}

func (p *TamagotchiPlugin) onJoin(msg YnMIrC.Message) {
	if !tamaIsChannel(msg.Channel) || !p.channelActive(msg.Channel) {
		return
	}
	if YnMIrC.IsPuppetSender(msg.Sender) || YnMIrC.IsPuppetSender(msg.Hostmask) {
		return
	}
	if p.bot != nil && strings.EqualFold(ynmMsgNick(msg), p.bot.GetNick()) {
		return
	}
	who, whoKey := tamaWho(msg)
	_, levelUp := p.care(msg.Channel, who, whoKey, "play", 30, func(pet *YnMDb.TamagotchiPet) {
		pet.Happiness += 2
		pet.XP += 1
	})
	p.afterCare(msg.Channel, levelUp)
}

// onDownloadDone: film/download finish = etetés minden aktív
// szobában. Ha a film nem !kell-kérésből jött, vicces üzenet:
// a robot RAM-ot zabált a rendszerből.
func (p *TamagotchiPlugin) onDownloadDone(title string) {
	if p.db == nil {
		return
	}
	requester := tamaMovieRequester(title)
	for _, channel := range p.activeChannels() {
		who := requester
		whoKey := "download"
		if who == "" || who == "*" {
			who = "vendégek"
		} else {
			whoKey = "acc:" + strings.ToLower(who)
		}
		applied, levelUp := p.care(channel, who, whoKey, "feed", 20, func(pet *YnMDb.TamagotchiPet) {
			pet.Satiety += 30
			pet.Happiness += 4
			pet.Clean -= 4
			pet.XP += 8
		})
		if !applied {
			continue
		}
		if p.bot != nil {
			if requester == "" || requester == "*" {
				p.bot.SendMessage(channel, fmt.Sprintf(
					"🤖🍗 %s jóllakott a letöltött filmmel... és közben felzabált pár RAM-ot is a rendszerből! 😄", tamagotchiName))
			} else {
				p.bot.SendMessage(channel, fmt.Sprintf(
					"🤖🍗 %s megetette %s robotot a kész filmmel, jóllakott!", requester, tamagotchiName))
			}
		}
		p.afterCare(channel, levelUp)
	}
}

func (p *TamagotchiPlugin) activeChannels() []string {
	if p.db == nil {
		return nil
	}
	pets, err := p.db.TamagotchiAllPets()
	seen := map[string]bool{}
	var out []string
	if err == nil {
		for _, pet := range pets {
			if p.channelActive(pet.Channel) && !seen[strings.ToLower(pet.Channel)] {
				seen[strings.ToLower(pet.Channel)] = true
				out = append(out, pet.Channel)
			}
		}
	}
	// #Magyar (www.ynm.hu csoport) akkor is, ha még nincs pet sor.
	if p.channelActive("#magyar") && !seen["#magyar"] {
		out = append(out, "#magyar")
	}
	return out
}

var tamaTitleClean = regexp.MustCompile(`[^a-z0-9]+`)

// tamaMovieRequester: ki kérte !kell-lel ezt a filmet (movies.db).
// Üres = nem kért film.
func tamaMovieRequester(title string) string {
	db, err := sql.Open("sqlite3", "file:./data/movies.db?mode=ro")
	if err != nil {
		return ""
	}
	defer db.Close()
	rows, err := db.Query(`SELECT title, requested_by FROM movies ORDER BY upload_date DESC LIMIT 300`)
	if err != nil {
		return ""
	}
	defer rows.Close()
	needle := tamaTitleClean.ReplaceAllString(strings.ToLower(title), " ")
	for rows.Next() {
		var t, by string
		if err := rows.Scan(&t, &by); err != nil {
			continue
		}
		key := strings.TrimSpace(tamaTitleClean.ReplaceAllString(strings.ToLower(t), " "))
		if key != "" && strings.Contains(" "+needle+" ", " "+key+" ") {
			return by
		}
	}
	return ""
}

// ---------- napi infó (max 3/nap/szoba, 08/13/19) ----------

func (p *TamagotchiPlugin) announceLoop() {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-p.stop:
			return
		case now := <-ticker.C:
			p.announceTick(now)
		}
	}
}

func (p *TamagotchiPlugin) announceTick(now time.Time) {
	if p.db == nil || p.bot == nil {
		return
	}
	hour := now.Hour()
	if hour != 8 && hour != 13 && hour != 19 {
		return
	}
	for _, channel := range p.activeChannels() {
		pet, err := p.db.TamagotchiGet(channel)
		if err != nil {
			continue
		}
		YnMDb.TamaDecay(pet, now)
		_ = p.db.TamagotchiSave(pet)
		birthday := pet.BornAt.Month() == now.Month() && pet.BornAt.Day() == now.Day() && YnMDb.TamaAgeDays(pet, now) >= 365
		hungry := pet.Satiety < 35
		thirsty := pet.Thirst < 35
		sick := pet.Health < 40
		dirty := pet.Clean < 30
		if pet.Deleted {
			continue
		}
		if hour != 8 && !hungry && !thirsty && !sick && !dirty && pet.Happiness >= 35 && !birthday {
			continue // este csak ha baj van; reggel napi állapot
		}
		ok, err := p.db.TamagotchiAnnounceInc(channel, 3)
		if err != nil || !ok {
			continue
		}
		msg := tamaStatusLine(tamaStageNick(channel, ""), pet, now)
		if birthday {
			msg = fmt.Sprintf("🤖🎂 Boldog születésnapot, %s! %d éves lett. ", tamagotchiName, int(YnMDb.TamaAgeYears(pet, now))) + msg
		}
		p.bot.SendMessage(channel, msg)
		YnMDebug.Logf("[Tamagotchi] napi infó %s: éhség=%.0f szomj=%.0f egészség=%.0f tisztaság=%.0f",
			channel, 100-pet.Satiety, 100-pet.Thirst, pet.Health, pet.Clean)
	}
}

func tamaStatusLine(nick string, pet *YnMDb.TamagotchiPet, now time.Time) string {
	mood := "😊"
	switch {
	case pet.Health < 40:
		mood = "🤒"
	case pet.Satiety < 25 || pet.Thirst < 25:
		mood = "🥺"
	case YnMDb.TamaNight(now):
		mood = "💤"
	}
	name := pet.Name
	if name == "" {
		name = tamagotchiName
	}
	emoji := map[string]string{"robot": "🤖", "cat": "🐱", "dragon": "🐲", "imp": "🧙"}[pet.Species]
	if emoji == "" {
		emoji = "🤖"
	}
	return fmt.Sprintf(emoji+" %s %s · %s · %d. szint · %.1f tama éves · 🍗 jóllakottság %.0f%% · 💧 szomjúság %.0f%% · ⚡ energia %.0f%% · 😊 boldogság %.0f%% · ❤️ egészség %.0f%% · 🧹 tisztaság %.0f%% · https://ynm-go.ynm.hu/tamagotchi/?room="+strings.ReplaceAll(pet.Channel, "#", "%%23"),
		name, mood,
		tamaStageName(nick, YnMDb.TamaStageForPet(pet, time.Now())), YnMDb.TamaLevel(pet.XP), YnMDb.TamaAgeYears(pet, now),
		pet.Satiety, pet.Thirst, pet.Energy, pet.Happiness, pet.Health, pet.Clean) + tamaHatchNote(pet, now)
}

// tamaSystemLine: robot rendszeradatai viccesen (RAM evés, CPU,
// disk, load hangulat, hálózat ivás, filmek gyomra, barátok).
func (p *TamagotchiPlugin) tamaSystemLine(nick, channel string) string {
	s := tamasys.Get()
	uptime := ""
	channels, users, roomUsers := 0, 0, 0
	if p.bot != nil {
		d := time.Since(p.bot.GetStartedAt())
		uptime = fmt.Sprintf("%dó %dp", int(d.Hours()), int(d.Minutes())%60)
		chans := p.bot.GetChannels()
		channels = len(chans)
		seen := map[string]bool{}
		for _, ch := range chans {
			for _, u := range p.bot.GetChannelUsers(ch) {
				seen[strings.ToLower(u)] = true
			}
		}
		users = len(seen)
		roomUsers = len(p.bot.GetChannelUsers(channel))
	}
	films := int64(0)
	if p.db != nil {
		films = p.db.TamagotchiActionCount(channel, "feed")
	}
	mood := tamaPick(channel, nick, "nyugodt", "calm", "calm", "спокойный", "ruhig")
	if s.Load1 > 2 {
		mood = tamaPick(channel, nick, "pörög", "turat", "busy", "крутится", "beschäftigt")
	} else if s.Load1 > 1 {
		mood = tamaPick(channel, nick, "dolgozik", "lucrează", "working", "работает", "arbeitet")
	}
	temp := ""
	if s.TempC > 0 {
		temp = fmt.Sprintf(" · 🌡️ %.0f°C", s.TempC)
	}
	return tamaPick(channel, nick,
		fmt.Sprintf("🍽️ RAM-ot eszik: %.0f MB · 🧠 CPU %.1f%% (%d szál) · 💾 disk %.0f GB (szabad %.0f GB) · 🎬 gyomrában %d film · 👥 ebben a szobában %d-en vannak · összesen %d barát %d szobában · ⏱️ ébren %s · load %.2f (%s)%s · 🌐 ivott %.0f MB hálózatot",
			s.RAMMB, s.CPUPct, s.Goroutines, s.DiskGB, s.DiskFreeGB, films, roomUsers, users, channels, uptime, s.Load1, mood, temp, s.NetRecvMB),
		fmt.Sprintf("🍽️ Mănâncă RAM: %.0f MB · 🧠 CPU %.1f%% (%d fire) · 💾 disc %.0f GB (liber %.0f GB) · 🎬 %d filme în burtă · 👥 %d în această cameră · %d prieteni în %d camere · ⏱️ treaz %s · load %.2f (%s)%s · 🌐 a băut %.0f MB rețea",
			s.RAMMB, s.CPUPct, s.Goroutines, s.DiskGB, s.DiskFreeGB, films, roomUsers, users, channels, uptime, s.Load1, mood, temp, s.NetRecvMB),
		fmt.Sprintf("🍽️ Eating RAM: %.0f MB · 🧠 CPU %.1f%% (%d threads) · 💾 disk %.0f GB (free %.0f GB) · 🎬 %d films in its belly · 👥 %d in this room · %d friends in %d rooms · ⏱️ awake %s · load %.2f (%s)%s · 🌐 drank %.0f MB of network",
			s.RAMMB, s.CPUPct, s.Goroutines, s.DiskGB, s.DiskFreeGB, films, roomUsers, users, channels, uptime, s.Load1, mood, temp, s.NetRecvMB),
		fmt.Sprintf("🍽️ Ест RAM: %.0f MB · 🧠 CPU %.1f%% (%d потоков) · 💾 диск %.0f ГБ (свободно %.0f ГБ) · 🎬 %d фильмов в животе · 👥 %d в этой комнате · %d друзей в %d комнатах · ⏱️ бодрствует %s · load %.2f (%s)%s · 🌐 выпил %.0f МБ сети",
			s.RAMMB, s.CPUPct, s.Goroutines, s.DiskGB, s.DiskFreeGB, films, roomUsers, users, channels, uptime, s.Load1, mood, temp, s.NetRecvMB), fmt.Sprintf("🍽️ Isst RAM: %.0f MB · 🧠 CPU %.1f%% (%d Threads) · 💾 Festplatte %.0f GB (frei %.0f GB) · 🎬 %d Filme in seinem Bauch · 👥 %d in diesem Raum · %d Freunde in %d Räumen · ⏱️ wach %s · Last %.2f (%s)%s · 🌐 hat %.0f MB Netzwerk getrunken",
			s.RAMMB, s.CPUPct, s.Goroutines, s.DiskGB, s.DiskFreeGB, films, roomUsers, users, channels, uptime, s.Load1, mood, temp, s.NetRecvMB))
}

// ---------- parancsok ----------

var tamagotchiCommands = map[string]bool{
	"tama": true, "etet": true, "itat": true, "jatszik": true,
	"altat": true, "simogat": true,
}

func (p *TamagotchiPlugin) HandleMessage(msg YnMIrC.Message) string {
	if msg.Replay {
		return ""
	}
	if msg.Command == "JOIN" {
		p.onJoin(msg)
		return ""
	}
	prefix := ynmCmdPrefix(p.admin, msg)
	cmd, args, ok := parseBotCommand(msg.Text, prefix)
	if ok {
		switch cmd {
		case "kell":
			p.onKell(msg)
			return "" // filmkérés plugin válaszol
		case "clear":
			p.onClear(msg)
			return "" // meglévő !clear viselkedés marad
		case "vicc", "nota":
			p.onLearn(msg)
			return ""
		}
		if tamagotchiCommands[cmd] {
			return p.handleCommand(msg, cmd, args)
		}
		return ""
	}
	p.onChat(msg)
	return ""
}

func (p *TamagotchiPlugin) handleCommand(msg YnMIrC.Message, cmd, args string) string {
	nick := ynmMsgNick(msg)
	channel := msg.Channel
	fields := strings.Fields(args)
	if len(fields) > 0 && tamaIsChannel(fields[0]) {
		channel = fields[0]
		fields = fields[1:]
	}
	if !tamaIsChannel(channel) {
		return tamaPick(channel, nick,
			"🤖 Tamagotchi szobában él: írd a szobában, vagy privátban így: !tama #Magyar",
			"🤖 Tamagotchi trăiește în cameră: scrie în cameră sau în privat: !tama #Magyar",
			"🤖 The Tamagotchi lives in a room: use it there, or in private: !tama #Magyar",
			"🤖 Тамагочи живёт в комнате: пишите там или в привате: !tama #Magyar", "🤖 Das Tamagotchi lebt in einem Raum: Verwende es dort oder privat: !tama #Magyar")
	}
	if !p.channelActive(channel) {
		// Inaktív szobában a gate a nem-ownert már némítja; ownernek
		// elmondjuk, hol kapcsolhatja be.
		return tamaPick(channel, nick,
			"🤖 Tamagotchi ebben a szobában ki van kapcsolva. Bekapcsolás: panel → Pluginok (Tamagotchi) + Szobák/Edit aktiválás.",
			"🤖 Tamagotchi este oprit în această cameră. Activare: panou → Pluginuri + Camere/Edit.",
			"🤖 Tamagotchi is off in this room. Enable: panel → Plugins (Tamagotchi) + Rooms/Edit activation.",
			"🤖 Тамагочи выключен в этой комнате. Включение: панель → Плагины + Комнаты/Edit.", "🤖 Tamagotchi ist in diesem Raum aus. Aktivieren: panel → Plugins (Tamagotchi) + Rooms/Edit-Aktivierung.")
	}
	if p.db == nil {
		return ""
	}
	who, whoKey := tamaWho(msg)

	if cmd == "tama" {
		if len(fields) > 0 && strings.EqualFold(fields[0], "top") {
			return p.topText(nick, channel)
		}
		pet, err := p.db.TamagotchiGet(channel)
		if err != nil || pet.Deleted {
			return tamaPick(channel, nick, "🤖 Ebben a szobában nincs Tamagotchi. Owner/admin létrehozhatja panelben.", "🤖 Nu există Tamagotchi aici.", "🤖 No Tamagotchi in this room. Owner/admin can create it in the panel.", "🤖 Здесь нет Тамагочи.", "🤖 Kein Tamagotchi in diesem Raum. Owner/Admin kann es im Panel erstellen.")
		}
		now := time.Now()
		YnMDb.TamaDecay(pet, now)
		_ = p.db.TamagotchiSave(pet)
		line := tamaStatusLine(tamaStageNick(channel, nick), pet, now) // rendszeradatok csak oldalon (Márkus, 2026-12-31)
		if pet.Health < 40 {
			line += tamaPick(channel, nick,
				" · 🤒 Beteg, simogasd meg (!simogat), az gyógyítja!",
				" · 🤒 E bolnav, mângâie-l (!simogat), îl vindecă!",
				" · 🤒 Sick, pet it (!simogat) to heal!",
				" · 🤒 Болеет, погладь (!simogat) — лечит!", " · 🤒 Krank, streichle es (!simogat), um es zu heilen!")
		} else if pet.Satiety < 25 {
			line += tamaPick(channel, nick,
				" · 🍗 Éhes! Film letöltés eteti, vagy !etet",
				" · 🍗 Îi e foame! Descărcarea de film îl hrănește, sau !etet",
				" · 🍗 Hungry! A finished film download feeds it, or !etet",
				" · 🍗 Голодный! Скачанный фильм кормит, или !etet", " · 🍗 Hungrig! Ein fertiger Film-Download füttert es, oder !etet")
		} else if pet.Thirst < 25 {
			line += tamaPick(channel, nick,
				" · 💧 Szomjas! !kell filmkérés itatja, vagy !itat",
				" · 💧 Îi e sete! Cererea !kell îl adapă, sau !itat",
				" · 💧 Thirsty! A !kell film request waters it, or !itat",
				" · 💧 Хочет пить! Запрос !kell поит, или !itat", " · 💧 Durstig! Eine !kell-Filmanfrage wässert es, oder !itat")
		}
		return line
	}

	// Gondozó parancsok névre szólóan.
	type careDef struct {
		action string
		limit  int
		apply  func(pet *YnMDb.TamagotchiPet)
		done   [5]string
		full   [5]string
	}
	defs := map[string]careDef{
		"etet": {"feed", 5, func(pet *YnMDb.TamagotchiPet) {
			pet.Satiety += 25
			pet.Clean -= 3
			pet.XP += 5
		}, [5]string{"🍗 %s megetette %s robotot, jóllakott!", "🍗 %s a hrănit robotul %s!", "🍗 %s fed the %s robot!", "🍗 %s покормил робота %s!", "🍗 %s hat den Roboter %s gefüttert!"},
			[5]string{"🤖 %s ma már eleget etette, tele a pocakja!", "🤖 %s l-a hrănit destul azi!", "🤖 %s already fed it enough today!", "🤖 %s уже достаточно кормил сегодня!", "🤖 %s hat ihn heute schon genug gefüttert!"}},
		"itat": {"water", 8, func(pet *YnMDb.TamagotchiPet) {
			pet.Thirst += 25
			pet.XP += 4
		}, [5]string{"💧 %s megitatta %s robotot!", "💧 %s a adăpat robotul %s!", "💧 %s gave water to the %s robot!", "💧 %s напоил робота %s!", "💧 %s hat dem Roboter %s Wasser gegeben!"},
			[5]string{"🤖 %s ma már eleget itatta!", "🤖 %s l-a adăpat destul azi!", "🤖 %s already watered it enough today!", "🤖 %s уже достаточно поил сегодня!", "🤖 %s hat ihn heute schon genug getränkt!"}},
		"jatszik": {"play", 5, func(pet *YnMDb.TamagotchiPet) {
			pet.Happiness += 15
			pet.Energy -= 5
			pet.XP += 5
		}, [5]string{"🎾 %s játszott %s robottal, nagyon boldog!", "🎾 %s s-a jucat cu robotul %s!", "🎾 %s played with the %s robot!", "🎾 %s поиграл с роботом %s!", "🎾 %s hat mit dem Roboter %s gespielt!"},
			[5]string{"🤖 %s ma már eleget játszott vele!", "🤖 %s s-a jucat destul azi!", "🤖 %s already played enough today!", "🤖 %s уже достаточно играл сегодня!", "🤖 %s hat heute schon genug mit ihm gespielt!"}},
		"altat": {"sleep", 3, func(pet *YnMDb.TamagotchiPet) {
			pet.Energy += 30
			pet.Happiness += 3
			pet.XP += 2
		}, [5]string{"😴 %s altatja %s robotot, töltődik...", "😴 %s culcă robotul %s, se încarcă...", "😴 %s put the %s robot to sleep, charging...", "😴 %s уложил робота %s спать, заряжается...", "😴 %s hat den Roboter %s schlafen gelegt, er lädt..."},
			[5]string{"🤖 %s ma már eleget altatta!", "🤖 %s l-a culcat destul azi!", "🤖 %s already put it to sleep enough today!", "🤖 %s уже достаточно укладывал сегодня!", "🤖 %s hat ihn heute schon genug schlafen gelegt!"}},
		"simogat": {"pet", 8, func(pet *YnMDb.TamagotchiPet) {
			pet.Happiness += 10
			pet.Health += 12 // simogatás gyógyít
			pet.XP += 3
		}, [5]string{"💗 %s megsimogatta %s robotot!", "💗 %s a mângâiat robotul %s!", "💗 %s petted the %s robot!", "💗 %s погладил робота %s!", "💗 %s hat den Roboter %s gestreichelt!"},
			[5]string{"🤖 %s ma már eleget simogatta!", "🤖 %s l-a mângâiat destul azi!", "🤖 %s already petted it enough today!", "🤖 %s уже достаточно гладил сегодня!", "🤖 %s hat ihn heute schon genug gestreichelt!"}},
	}
	def := defs[cmd]
	applied, levelUp := p.care(channel, who, whoKey, def.action, def.limit, def.apply)
	p.afterCare(channel, levelUp)
	if !applied {
		return fmt.Sprintf(tamaPick(channel, nick, def.full[0], def.full[1], def.full[2], def.full[3], def.full[4]), who)
	}
	return fmt.Sprintf(tamaPick(channel, nick, def.done[0], def.done[1], def.done[2], def.done[3], def.done[4]), who, tamagotchiName)
}

// topText: külön top etettek/itattak/játszottak/takarítottak.
func (p *TamagotchiPlugin) topText(nick, channel string) string {
	groups := []struct {
		label   [5]string
		actions []string
	}{
		{[5]string{"🍗 Etettek", "🍗 Au hrănit", "🍗 Fed", "🍗 Кормили", "🍗 Gefüttert"}, []string{"feed"}},
		{[5]string{"💧 Itattak", "💧 Au adăpat", "💧 Watered", "💧 Поили", "💧 Getränkt"}, []string{"water"}},
		{[5]string{"🎾 Játszottak", "🎾 S-au jucat", "🎾 Played", "🎾 Играли", "🎾 Gespielt"}, []string{"play"}},
		{[5]string{"🧹 Takarítottak", "🧹 Au curățat", "🧹 Cleaned", "🧹 Убирали", "🧹 Geputzt"}, []string{"clean"}},
	}
	var parts []string
	for _, g := range groups {
		rank, err := p.db.TamagotchiRanking(channel, g.actions, 3)
		if err != nil || len(rank) == 0 {
			continue
		}
		var names []string
		for _, r := range rank {
			names = append(names, fmt.Sprintf("%s (%d)", r.Who, r.Count))
		}
		parts = append(parts, tamaPick(channel, nick, g.label[0], g.label[1], g.label[2], g.label[3], g.label[4])+": "+strings.Join(names, ", "))
	}
	if len(parts) == 0 {
		return tamaPick(channel, nick,
			"🤖 Még senki nem gondozta. Beszélgess, kérj filmet (!kell), vagy !etet !itat !jatszik",
			"🤖 Nimeni nu l-a îngrijit încă. Vorbește, cere film (!kell) sau !etet !itat !jatszik",
			"🤖 Nobody cared for it yet. Chat, request a film (!kell), or !etet !itat !jatszik",
			"🤖 Ещё никто не ухаживал. Общайся, запроси фильм (!kell) или !etet !itat !jatszik", "🤖 Noch niemand hat sich darum gekümmert. Chatte, fordere einen Film an (!kell), oder !etet !itat !jatszik")
	}
	return "🤖 " + tamagotchiName + " gondozói · " + strings.Join(parts, " · ")
}

func tamaHatchNote(pet *YnMDb.TamagotchiPet, now time.Time) string {
	left := YnMDb.TamaHatchDaysLeft(pet, now)
	if left <= 0 {
		return ""
	}
	return fmt.Sprintf(" · 🥚 kikelés %d nap múlva", left)
}

// Automata plugin gondozás: ha szobára aktív automata plugin
// (székelyhon/hírek/vicc/nota/film jelzés stb.), bot bármilyen
// szobai kiírása eteti/itatja/boldogítja. Ha nincs, manuális kell.
var tamaAutoPlugins = []string{"enable_szekelyhon", "enable_hirek", "enable_vicc", "enable_joke", "enable_nota", "enable_movie_completion", "enable_media_activity", "enable_nevnap", "enable_horoszkop", "enable_idojaras_riasztas", "enable_weekly_report", "enable_torrent_rss", "enable_emlekezteto", "enable_transmission"}

func (p *TamagotchiPlugin) onBotOutgoing(channel, text string) {
	if !p.channelActive(channel) || strings.Contains(text, "/tamagotchi") || strings.HasPrefix(text, "🤖") {
		return
	}
	auto := false
	for _, k := range tamaAutoPlugins {
		if a, ok, err := p.db.ChannelPluginActive(k, channel); err == nil && ok && a {
			auto = true
			break
		}
	}
	if !auto {
		return
	}
	p.mu.Lock()
	last := p.lastAuto[strings.ToLower(channel)]
	if time.Since(last) < 10*time.Minute {
		p.mu.Unlock()
		return
	}
	p.lastAuto[strings.ToLower(channel)] = time.Now()
	p.mu.Unlock()
	p.care(channel, "YnM-Go", "auto:bot", "auto", 12, func(pet *YnMDb.TamagotchiPet) {
		pet.Satiety += 4
		pet.Thirst += 3
		pet.Happiness += 4
		pet.Clean += 1
		pet.XP += 2
	})
}
