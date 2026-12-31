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

// One-time confirmation codes for !fb, following the !die pattern:
// the preview goes privately to the owner with a random code; the
// post only goes out when the owner sends the code back privately
// within the expiry. The code is kept only as a SHA-256 hash in
// memory, bound to the requesting identity + transport, allows a
// few attempts, and is never logged. A code typed in a channel or
// group is burned immediately.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	CodeTTL      = 2 * time.Minute
	MaxAttempts  = 3
	codeLength   = 8
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // no 0/O/1/I/L
)

type pending struct {
	hash     string
	identity string
	post     Post
	expires  time.Time
	attempts int
}

// Confirmer holds at most one pending post confirmation.
type Confirmer struct {
	mu      sync.Mutex
	pending *pending
	now     func() time.Time
}

// NewConfirmer creates an empty confirmer.
func NewConfirmer() *Confirmer {
	return &Confirmer{now: time.Now}
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}

func generateCode() (string, error) {
	var b strings.Builder
	max := big.NewInt(int64(len(codeAlphabet)))
	for i := 0; i < codeLength; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(codeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// Issue creates a fresh code for identity+post, replacing any
// previous pending confirmation.
func (c *Confirmer) Issue(identity string, post Post) (string, error) {
	code, err := generateCode()
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = &pending{
		hash:     hashCode(code),
		identity: identity,
		post:     post,
		expires:  c.now().Add(CodeTTL),
	}
	return code, nil
}

// ConfirmResult is the outcome of a code check.
type ConfirmResult int

const (
	ConfirmNoPending ConfirmResult = iota
	ConfirmExpired
	ConfirmWrongIdentity
	ConfirmWrongCode
	ConfirmTooManyAttempts
	ConfirmOK
)

// Confirm checks a code. A correct code is consumed (single use)
// and the pending post returned; wrong codes count towards the
// attempt limit, after which the pending post is destroyed.
func (c *Confirmer) Confirm(identity, code string) (Post, ConfirmResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		return Post{}, ConfirmNoPending
	}
	if c.now().After(c.pending.expires) {
		c.pending = nil
		return Post{}, ConfirmExpired
	}
	if identity != c.pending.identity {
		return Post{}, ConfirmWrongIdentity
	}
	if subtle.ConstantTimeCompare([]byte(hashCode(code)), []byte(c.pending.hash)) == 1 {
		post := c.pending.post
		c.pending = nil
		return post, ConfirmOK
	}
	c.pending.attempts++
	if c.pending.attempts >= MaxAttempts {
		c.pending = nil
		return Post{}, ConfirmTooManyAttempts
	}
	return Post{}, ConfirmWrongCode
}

// Invalidate burns any pending code (e.g. it was typed in a channel).
func (c *Confirmer) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = nil
}

// HasPending reports whether a confirmation is waiting (tests).
func (c *Confirmer) HasPending() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pending != nil
}

// IsCodeShape reports whether arg looks like a confirmation code
// (single token, code alphabet/length), as opposed to post text.
func IsCodeShape(arg string) bool {
	arg = strings.ToUpper(strings.TrimSpace(arg))
	if len(arg) != codeLength {
		return false
	}
	for _, r := range arg {
		if !strings.ContainsRune(codeAlphabet, r) {
			return false
		}
	}
	return true
}

// --- panel draft (single slot, editable before publishing) ---

// Draft is the panel-created post waiting for the owner's publish
// button. Stored 0600; it contains the owner's unpublished text.
type Draft struct {
	ID        string    `json:"id"`
	Post      Post      `json:"post"`
	UpdatedAt time.Time `json:"updated_at"`
}

var draftMu sync.Mutex

// SaveDraft renders and stores the panel draft, returning it with
// the full preview text.
func SaveDraft(template, title, body, link, image string) (*Draft, error) {
	post, err := Render(template, title, body, link, image)
	if err != nil {
		return nil, err
	}
	idBytes := make([]byte, 8)
	if _, err := rand.Read(idBytes); err != nil {
		return nil, err
	}
	d := &Draft{ID: hex.EncodeToString(idBytes), Post: post, UpdatedAt: Now()}
	draftMu.Lock()
	defer draftMu.Unlock()
	data, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	path := DraftPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return nil, err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, err
	}
	return d, nil
}

// LoadDraft returns the stored panel draft, or nil when none.
func LoadDraft() *Draft {
	draftMu.Lock()
	defer draftMu.Unlock()
	data, err := os.ReadFile(DraftPath())
	if err != nil {
		return nil
	}
	var d Draft
	if json.Unmarshal(data, &d) != nil || d.ID == "" {
		return nil
	}
	return &d
}

// ClearDraft removes the panel draft after publishing/discarding.
func ClearDraft() {
	draftMu.Lock()
	defer draftMu.Unlock()
	_ = os.Remove(DraftPath())
}
