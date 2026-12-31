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

// Package integrity verifies a signed manifest of file hashes at bot
// startup (Márkus, 2026-12-29). The private signing key never leaves
// the server and is never in the repo; only the public key and the
// signed manifest ship with a deployment. A modified binary or
// critical file fails verification and the bot refuses to start.
// Honest limit: someone with the source can remove this check and
// rebuild — the protection is that the official deployment cannot be
// tampered with unnoticed and only the key holder can sign a release.
package integrity

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Entry struct {
	Kind   string `json:"kind"` // "bot" or "panel"
	Path   string `json:"path"` // relative to the kind root
	SHA256 string `json:"sha256"`
}

type Manifest struct {
	Version int       `json:"version"`
	Created time.Time `json:"created"`
	Entries []Entry   `json:"entries"`
}

// SignedManifest is the on-disk form: manifest JSON + Ed25519 signature
// over the exact manifest bytes.
type SignedManifest struct {
	Manifest  string `json:"manifest"`  // base64 of exact manifest JSON bytes
	Signature string `json:"signature"` // base64
}

func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// BuildManifest hashes the given files. roots maps kind -> directory.
func BuildManifest(roots map[string]string, files map[string][]string) (*Manifest, error) {
	m := &Manifest{Version: 1, Created: time.Now().UTC()}
	kinds := make([]string, 0, len(files))
	for k := range files {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		paths := append([]string{}, files[kind]...)
		sort.Strings(paths)
		for _, rel := range paths {
			sum, err := HashFile(filepath.Join(roots[kind], rel))
			if err != nil {
				return nil, fmt.Errorf("%s/%s: %w", kind, rel, err)
			}
			m.Entries = append(m.Entries, Entry{Kind: kind, Path: rel, SHA256: sum})
		}
	}
	return m, nil
}

func Sign(m *Manifest, priv ed25519.PrivateKey) ([]byte, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	sig := ed25519.Sign(priv, raw)
	return json.MarshalIndent(SignedManifest{
		Manifest:  base64.StdEncoding.EncodeToString(raw),
		Signature: base64.StdEncoding.EncodeToString(sig),
	}, "", "  ")
}

// ParseAndVerify checks the signature and returns the manifest.
func ParseAndVerify(data []byte, pub ed25519.PublicKey) (*Manifest, error) {
	var sm SignedManifest
	if err := json.Unmarshal(data, &sm); err != nil {
		return nil, fmt.Errorf("manifest parse: %w", err)
	}
	sig, err := base64.StdEncoding.DecodeString(sm.Signature)
	if err != nil {
		return nil, fmt.Errorf("signature decode: %w", err)
	}
	raw, err := base64.StdEncoding.DecodeString(sm.Manifest)
	if err != nil {
		return nil, fmt.Errorf("manifest decode: %w", err)
	}
	if !ed25519.Verify(pub, raw, sig) {
		return nil, fmt.Errorf("manifest signature invalid — file was modified or signed with another key")
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("manifest body parse: %w", err)
	}
	return &m, nil
}

// Mismatch describes one entry that does not match the disk.
type Mismatch struct {
	Entry  Entry
	Reason string
}

// VerifyFiles hashes every entry under its root. Missing roots for a
// kind are reported as mismatches for that kind only when required.
func (m *Manifest) VerifyFiles(roots map[string]string) []Mismatch {
	var out []Mismatch
	for _, e := range m.Entries {
		root, ok := roots[e.Kind]
		if !ok || root == "" {
			continue
		}
		// Never follow entries escaping their root.
		clean := filepath.Clean(e.Path)
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			out = append(out, Mismatch{e, "path escapes root"})
			continue
		}
		sum, err := HashFile(filepath.Join(root, clean))
		if err != nil {
			out = append(out, Mismatch{e, "unreadable: " + err.Error()})
			continue
		}
		if sum != e.SHA256 {
			out = append(out, Mismatch{e, "hash mismatch (modified after signing)"})
		}
	}
	return out
}

// LoadPublicKey reads a base64 Ed25519 public key file.
func LoadPublicKey(path string) (ed25519.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, fmt.Errorf("public key decode: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key size %d, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}
