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

package ynmapi

// Tamagotchi nyilvános élő adat a ynm-go.ynm.hu/tamagotchi oldalnak
// (Márkus, 2026-12-31). Csak aktív szobák robotja + gondozói
// rangsorok (regisztrált nick névvel, vendégek összevontan).

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMDb"
	"git.ynm.hu/markus/YnM-Go/internal/tamasys"
)

type tamaRankJSON struct {
	Who   string `json:"who"`
	Count int64  `json:"count"`
}

type tamaPetJSON struct {
	Channel   string         `json:"channel"`
	Name      string         `json:"name"`
	Species   string         `json:"species"`
	Stage     string         `json:"stage"`
	Level     int            `json:"level"`
	XP        float64        `json:"xp"`
	AgeDays   int            `json:"age_days"`
	AgeYears  float64        `json:"age_years"`
	HatchDays int            `json:"hatch_days_left"`
	BornAt    string         `json:"born_at"`
	Satiety   float64        `json:"satiety"`
	Thirst    float64        `json:"thirst"`
	Energy    float64        `json:"energy"`
	Happiness float64        `json:"happiness"`
	Health    float64        `json:"health"`
	Clean     float64        `json:"clean"`
	Sick      bool           `json:"sick"`
	Sleeping  bool           `json:"sleeping"`
	CareCount int64          `json:"care_count"`
	TopFeed   []tamaRankJSON `json:"top_feed"`
	TopWater  []tamaRankJSON `json:"top_water"`
	TopPlay   []tamaRankJSON `json:"top_play"`
	TopClean  []tamaRankJSON `json:"top_clean"`
	Films     int64          `json:"films_belly"`
	System    tamasys.Stats  `json:"system"`
	UptimeSec int64          `json:"bot_uptime_sec"`
	Channels  int            `json:"bot_channels"`
	Users     int            `json:"bot_users"`
}

func (p *YnMApiPlugin) handleTamagotchiConfig(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","application/json")
 if p.adminPlugin==nil||p.adminPlugin.Db==nil{http.Error(w,`{"success":false}`,500);return}
 db:=p.adminPlugin.Db
 if r.Method==http.MethodPost{
  var in struct{Channel string `json:"channel"`;Name string `json:"name"`;Species string `json:"species"`;Action string `json:"action"`}
  if json.NewDecoder(r.Body).Decode(&in)!=nil||strings.TrimSpace(in.Channel)==""{http.Error(w,`{"success":false,"error":"bad request"}`,400);return}
  actor:=strings.TrimSpace(r.Header.Get("X-Username")); isOwner:=strings.EqualFold(p.GetUserEffectiveRole(actor),"owner")
  if in.Action=="reset"||in.Action=="delete"{
   if err:=db.TamagotchiLifecycle(in.Channel,actor,isOwner,in.Action=="delete");err!=nil{http.Error(w,`{"success":false,"error":"only creator admin or owner (or after 1 real year)"}`,403);return}
  } else if err:=db.TamagotchiSetConfig(in.Channel,in.Name,in.Species,actor);err!=nil{http.Error(w,`{"success":false,"error":"invalid config"}`,400);return}
  pet,_:=db.TamagotchiGet(in.Channel)
  _=json.NewEncoder(w).Encode(map[string]interface{}{"success":true,"channel":pet.Channel,"name":pet.Name,"species":pet.Species,"creator":pet.Creator,"generation":pet.Generation,"deleted":pet.Deleted});return
 }
 ch:=r.URL.Query().Get("channel")
 if ch==""{http.Error(w,`{"success":false}`,400);return}
 pet,err:=db.TamagotchiGet(ch);if err!=nil{http.Error(w,`{"success":false}`,500);return}
 _=json.NewEncoder(w).Encode(map[string]interface{}{"success":true,"channel":pet.Channel,"name":pet.Name,"species":pet.Species,"creator":pet.Creator,"generation":pet.Generation,"deleted":pet.Deleted})
}
func (p *YnMApiPlugin) handleTamagotchi(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if p.adminPlugin == nil || p.adminPlugin.Db == nil {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"pets": []tamaPetJSON{}})
		return
	}
	db := p.adminPlugin.Db
	pets, err := db.TamagotchiAllPets()
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"pets": []tamaPetJSON{}})
		return
	}
	now := time.Now()
	out := []tamaPetJSON{}
	rank := func(channel, action string) []tamaRankJSON {
		rows, err := db.TamagotchiRanking(channel, []string{action}, 5)
		res := []tamaRankJSON{}
		if err != nil {
			return res
		}
		for _, row := range rows {
			res = append(res, tamaRankJSON{Who: row.Who, Count: row.Count})
		}
		return res
	}
	for i := range pets {
		pet := pets[i]
		active, ok, err := db.ChannelPluginActive("enable_tamagotchi", pet.Channel)
		if err != nil || !ok || !active || pet.Deleted {
			continue
		}
		YnMDb.TamaDecay(&pet, now)
		out = append(out, tamaPetJSON{
			Channel: pet.Channel, Name: pet.Name, Species: pet.Species,
			Stage: YnMDb.TamaStageForPet(&pet, now), Level: YnMDb.TamaLevel(pet.XP),
			XP: pet.XP, AgeDays: YnMDb.TamaAgeDays(&pet, now), AgeYears: YnMDb.TamaAgeYears(&pet, now), HatchDays: YnMDb.TamaHatchDaysLeft(&pet, now),
			BornAt:  pet.BornAt.Format("2006-01-02"),
			Satiety: pet.Satiety, Thirst: pet.Thirst, Energy: pet.Energy,
			Happiness: pet.Happiness, Health: pet.Health, Clean: pet.Clean,
			Sick: pet.Health < 40, Sleeping: YnMDb.TamaNight(now),
			CareCount: pet.CareCount,
			TopFeed:   rank(pet.Channel, "feed"),
			TopWater:  rank(pet.Channel, "water"),
			TopPlay:   rank(pet.Channel, "play"),
			TopClean:  rank(pet.Channel, "clean"),
			Films:     db.TamagotchiActionCount(pet.Channel, "feed"),
			System:    tamasys.Get(),
		})
	}
	if p.client != nil {
		chans := p.client.GetChannels()
		seen := map[string]bool{}
		for _, ch := range chans {
			for _, u := range p.client.GetChannelUsers(ch) {
				seen[u] = true
			}
		}
		for i := range out {
			out[i].UptimeSec = int64(time.Since(p.client.GetStartedAt()).Seconds())
			out[i].Channels = len(chans)
			out[i].Users = len(seen)
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"pets": out})
}

// handleTamagotchiCare: vendég gondozás böngészőből (Márkus,
// 2026-12-31). Csak localhostról hívható (a tamagotchi oldal PHP-ja
// hívja), állapot DB-ben perzisztens, frissítés után ugyanott van.
// Vendégek összevontan "vendégek" néven, nick/telefon/IP nem tárolódik
// (csak hash kulcs a napi limithez). Napi limit vendégenként ugyanaz,
// mint a parancsoknál + globális napi sapka szobánként.
func (p *YnMApiPlugin) handleTamagotchiCare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, `{"success":false,"error":"method"}`, 405)
		return
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	host = strings.Trim(host, "[]")
	if host != "127.0.0.1" && host != "::1" {
		http.Error(w, `{"success":false,"error":"local only"}`, 403)
		return
	}
	if p.adminPlugin == nil || p.adminPlugin.Db == nil {
		http.Error(w, `{"success":false}`, 500)
		return
	}
	var in struct {
		Channel string `json:"channel"`
		Action  string `json:"action"`
		Guest   string `json:"guest"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		http.Error(w, `{"success":false,"error":"bad request"}`, 400)
		return
	}
	channel := strings.ToLower(strings.TrimSpace(in.Channel))
	if channel == "" {
		channel = "#magyar"
	}
	if !strings.HasPrefix(channel, "#") || len(channel) > 64 {
		http.Error(w, `{"success":false,"error":"bad channel"}`, 400)
		return
	}
	type careDef struct {
		limit, global int
		apply         func(pet *YnMDb.TamagotchiPet)
	}
	defs := map[string]careDef{
		"feed":  {5, 60, func(pet *YnMDb.TamagotchiPet) { pet.Satiety += 25; pet.Clean -= 3; pet.XP += 5 }},
		"water": {8, 80, func(pet *YnMDb.TamagotchiPet) { pet.Thirst += 25; pet.XP += 4 }},
		"play":  {5, 60, func(pet *YnMDb.TamagotchiPet) { pet.Happiness += 15; pet.Energy -= 5; pet.XP += 5 }},
		"pet":   {8, 80, func(pet *YnMDb.TamagotchiPet) { pet.Happiness += 10; pet.Health += 12; pet.XP += 3 }},
		"sleep": {3, 40, func(pet *YnMDb.TamagotchiPet) { pet.Energy += 30; pet.Happiness += 3; pet.XP += 2 }},
		"clean": {5, 60, func(pet *YnMDb.TamagotchiPet) { pet.Clean += 45; pet.Health += 4; pet.Happiness += 3; pet.XP += 3 }},
	}
	def, ok := defs[strings.ToLower(strings.TrimSpace(in.Action))]
	if !ok {
		http.Error(w, `{"success":false,"error":"bad action"}`, 400)
		return
	}
	db := p.adminPlugin.Db
	active, found, err := db.ChannelPluginActive("enable_tamagotchi", channel)
	if err != nil || !found || !active {
		http.Error(w, `{"success":false,"error":"inactive"}`, 404)
		return
	}
	guest := strings.TrimSpace(in.Guest)
	if len(guest) < 8 || len(guest) > 64 {
		guest = "anon"
	}
	// Flood ellen: naponta összesen max 10 webes kattintás, akárki, bármelyik akció.
	_ = guest
	used, err := db.TamagotchiDailySum(channel, "webguest:all")
	if err != nil || used >= 10 {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "daily_limit"})
		return
	}
	if ok, err := db.TamagotchiDailyInc(channel, "webguest:all", "total", 10-used); err != nil || !ok {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "daily_limit"})
		return
	}
	pet, err := db.TamagotchiGet(channel)
	if err != nil || pet.Deleted {
		http.Error(w, `{"success":false}`, 404)
		return
	}
	now := time.Now()
	YnMDb.TamaDecay(pet, now)
	def.apply(pet)
	pet.Satiety = YnMDb.TamaClamp(pet.Satiety)
	pet.Thirst = YnMDb.TamaClamp(pet.Thirst)
	pet.Energy = YnMDb.TamaClamp(pet.Energy)
	pet.Happiness = YnMDb.TamaClamp(pet.Happiness)
	pet.Health = YnMDb.TamaClamp(pet.Health)
	pet.Clean = YnMDb.TamaClamp(pet.Clean)
	pet.CareCount++
	if err := db.TamagotchiSave(pet); err != nil {
		http.Error(w, `{"success":false}`, 500)
		return
	}
	_ = db.TamagotchiLogCare(channel, "vendégek", in.Action)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true, "channel": channel, "stage": YnMDb.TamaStageForPet(pet, now),
		"satiety": pet.Satiety, "thirst": pet.Thirst, "energy": pet.Energy,
		"happiness": pet.Happiness, "health": pet.Health, "clean": pet.Clean,
		"care_count": pet.CareCount,
	})
}
