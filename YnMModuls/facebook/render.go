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

package facebook

// Post templates (Márkus, 2026-12-30: "Sablonokkal, teljes
// leírással menjen"). Command form:
//
//	!fb <szöveg>                                        plain post
//	!fb frissites <cím> | <teljes leírás>
//	!fb uj-szolgaltatas <cím> | <leírás> | link: https://... | kep: https://...
//	!fb karbantartas <cím> | <leírás>
//	!fb forum <cím> | <leírás> | link: https://forum.ynm.hu/...
//
// Template names work with or without Hungarian accents. The
// description may contain several lines or ";" separated points;
// they render as a ✅ list. Public wording rule: templates state
// that Márkus built and directs the YnM system and the AI only
// helps — never that an AI built the system.

import (
	"fmt"
	"strings"
)

// Template IDs.
const (
	TemplatePlain       = "sima"
	TemplateUpdate      = "frissites"
	TemplateNewService  = "uj-szolgaltatas"
	TemplateMaintenance = "karbantartas"
	TemplateForum       = "forum"
)

// Templates in panel display order.
var Templates = []struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}{
	{TemplatePlain, "Sima poszt"},
	{TemplateUpdate, "🔄 Frissítés"},
	{TemplateNewService, "✨ Új szolgáltatás"},
	{TemplateMaintenance, "🛠️ Karbantartás"},
	{TemplateForum, "💬 Fórum téma"},
}

// humanFooter is the public wording line: a human is behind YnM.
const humanFooter = "Az YnM rendszert Márkus építette és irányítja, az AI csak segít."

func foldName(s string) string {
	r := strings.NewReplacer(
		"á", "a", "é", "e", "í", "i", "ó", "o", "ö", "o", "ő", "o",
		"ú", "u", "ü", "u", "ű", "u", "_", "-", " ", "-",
	)
	return r.Replace(strings.ToLower(strings.TrimSpace(s)))
}

// NormalizeTemplate maps a typed template name (accents optional) to
// its ID, or "" when it is not a template name.
func NormalizeTemplate(name string) string {
	switch foldName(name) {
	case "sima", "poszt", "plain":
		return TemplatePlain
	case "frissites", "frissítés", "update":
		return TemplateUpdate
	case "uj-szolgaltatas", "ujszolgaltatas", "uj", "new-service":
		return TemplateNewService
	case "karbantartas", "maintenance":
		return TemplateMaintenance
	case "forum", "fórum":
		return TemplateForum
	}
	return ""
}

// splitFields splits "title | description | link: URL | kep: URL"
// into title, description, link and image. Segments starting with
// link:/kep:/kép:/image: are extracted wherever they appear; the
// remaining segments keep their order (first = title for templates,
// the rest joined as the description).
func splitFields(rest string) (title, body, link, image string) {
	var parts []string
	for _, seg := range strings.Split(rest, "|") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		lower := foldName(seg)
		switch {
		case strings.HasPrefix(lower, "link:"):
			link = strings.TrimSpace(seg[len("link:"):])
		case strings.HasPrefix(lower, "kep:"):
			image = strings.TrimSpace(seg[len("kep:"):])
		case strings.HasPrefix(lower, "kép:"):
			image = strings.TrimSpace(seg[len("kép:"):])
		case strings.HasPrefix(lower, "image:"):
			image = strings.TrimSpace(seg[len("image:"):])
		default:
			parts = append(parts, seg)
		}
	}
	if len(parts) > 0 {
		title = parts[0]
	}
	if len(parts) > 1 {
		body = strings.Join(parts[1:], "\n")
	}
	return title, body, link, image
}

// ParseCommand turns the text after !fb into a rendered Post. A
// leading template name selects a template; anything else is a plain
// post whose text is used as typed (link:/kep: segments still work).
func ParseCommand(arg string) (Post, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return Post{}, fmt.Errorf("üres poszt")
	}
	fields := strings.Fields(arg)
	if tmpl := NormalizeTemplate(fields[0]); tmpl != "" && tmpl != TemplatePlain {
		rest := strings.TrimSpace(arg[len(fields[0]):])
		title, body, link, image := splitFields(rest)
		return Render(tmpl, title, body, link, image)
	}
	if NormalizeTemplate(fields[0]) == TemplatePlain {
		arg = strings.TrimSpace(arg[len(fields[0]):])
		if arg == "" {
			return Post{}, fmt.Errorf("üres poszt")
		}
	}
	title, body, link, image := splitFields(arg)
	text := title
	if body != "" {
		text = title + "\n" + body
	}
	return Render(TemplatePlain, "", text, link, image)
}

// descriptionBlock renders the full description: several lines or
// ";" separated points become a ✅ list, a single paragraph stays a
// paragraph.
func descriptionBlock(body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	var items []string
	for _, line := range strings.Split(body, "\n") {
		for _, part := range strings.Split(line, ";") {
			part = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(part), "-•✅* "))
			if part != "" {
				items = append(items, part)
			}
		}
	}
	if len(items) >= 2 {
		var b strings.Builder
		for i, item := range items {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString("✅ " + item)
		}
		return b.String()
	}
	return body
}

// Render builds the final Facebook message for a template. For the
// plain template body is the whole text, used unchanged.
func Render(template, title, body, link, image string) (Post, error) {
	template = NormalizeTemplate(template)
	if template == "" {
		template = TemplatePlain
	}
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	link = strings.TrimSpace(link)
	image = strings.TrimSpace(image)
	if link != "" && !validHTTPURL(link) {
		return Post{}, fmt.Errorf("érvénytelen link URL")
	}
	if image != "" && !validHTTPURL(image) {
		return Post{}, fmt.Errorf("érvénytelen kép URL")
	}

	var text string
	switch template {
	case TemplatePlain:
		text = body
		if text == "" {
			text = title
		}
		if text == "" {
			return Post{}, fmt.Errorf("üres poszt")
		}
	case TemplateUpdate, TemplateNewService, TemplateMaintenance, TemplateForum:
		if title == "" {
			return Post{}, fmt.Errorf("sablonhoz cím kell: !fb %s <cím> | <teljes leírás>", template)
		}
		var header, defaultLink string
		switch template {
		case TemplateUpdate:
			header = "🔄 Frissítés – " + title
			defaultLink = "https://ynm-go.ynm.hu"
		case TemplateNewService:
			header = "✨ Új szolgáltatás – " + title
			defaultLink = "https://ynm-go.ynm.hu"
		case TemplateMaintenance:
			header = "🛠️ Karbantartás – " + title
			defaultLink = "https://ynm-go.ynm.hu"
		case TemplateForum:
			header = "💬 Fórum téma – " + title
			defaultLink = "https://forum.ynm.hu"
		}
		shownLink := link
		if shownLink == "" {
			shownLink = defaultLink
			link = defaultLink
		}
		var b strings.Builder
		b.WriteString(header)
		if desc := descriptionBlock(body); desc != "" {
			b.WriteString("\n\n" + desc)
		}
		b.WriteString("\n\n👉 " + shownLink)
		b.WriteString("\n\n" + humanFooter)
		b.WriteString("\n\n#YnM #YnMGo")
		if template == TemplateForum {
			b.WriteString(" #Forum")
		}
		text = b.String()
	}
	return Post{
		Template: template,
		Title:    title,
		Body:     body,
		Text:     text,
		Link:     link,
		Image:    image,
	}, nil
}
