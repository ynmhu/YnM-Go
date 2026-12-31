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

// ynm-integrity: keygen / sign / verify for the YnM-Go signed manifest.
// The private key stays on the server (0600, root), never in the repo.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"git.ynm.hu/markus/YnM-Go/internal/integrity"
)

func fatal(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "ynm-integrity: "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		fatal("usage: ynm-integrity keygen|sign|verify [flags]")
	}
	switch os.Args[1] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ExitOnError)
		privPath := fs.String("priv", "", "private key output path (0600)")
		pubPath := fs.String("pub", "", "public key output path")
		fs.Parse(os.Args[2:])
		if *privPath == "" || *pubPath == "" {
			fatal("keygen needs -priv and -pub")
		}
		if _, err := os.Stat(*privPath); err == nil {
			fatal("private key already exists: %s (refusing to overwrite)", *privPath)
		}
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			fatal("keygen: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(*privPath), 0700); err != nil {
			fatal("mkdir: %v", err)
		}
		if err := os.WriteFile(*privPath, []byte(base64.StdEncoding.EncodeToString(priv)+"\n"), 0600); err != nil {
			fatal("write priv: %v", err)
		}
		if err := os.WriteFile(*pubPath, []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0644); err != nil {
			fatal("write pub: %v", err)
		}
		fmt.Println("keypair written; private key stays on this server only")
	case "sign":
		fs := flag.NewFlagSet("sign", flag.ExitOnError)
		privPath := fs.String("priv", "", "private key path")
		out := fs.String("out", "", "signed manifest output")
		botRoot := fs.String("bot-root", ".", "bot directory")
		panelRoot := fs.String("panel-root", "", "panel directory (optional)")
		fs.Parse(os.Args[2:])
		if *privPath == "" || *out == "" {
			fatal("sign needs -priv and -out")
		}
		raw, err := os.ReadFile(*privPath)
		if err != nil {
			fatal("read priv: %v", err)
		}
		privBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(privBytes) != ed25519.PrivateKeySize {
			fatal("private key invalid")
		}
		files := map[string][]string{"bot": {"YnM-Go"}}
		roots := map[string]string{"bot": *botRoot}
		if *panelRoot != "" {
			roots["panel"] = *panelRoot
			var panelFiles []string
			for _, sub := range []string{"inc", "js", "api", "css"} {
				entries, _ := filepath.Glob(filepath.Join(*panelRoot, sub, "*"))
				for _, e := range entries {
					if info, err := os.Stat(e); err == nil && !info.IsDir() {
						rel, _ := filepath.Rel(*panelRoot, e)
						panelFiles = append(panelFiles, rel)
					}
				}
			}
			for _, top := range []string{"panel.php", "index.php", "auth.php", "config.php"} {
				if _, err := os.Stat(filepath.Join(*panelRoot, top)); err == nil {
					panelFiles = append(panelFiles, top)
				}
			}
			sort.Strings(panelFiles)
			files["panel"] = panelFiles
		}
		m, err := integrity.BuildManifest(roots, files)
		if err != nil {
			fatal("build manifest: %v", err)
		}
		signed, err := integrity.Sign(m, ed25519.PrivateKey(privBytes))
		if err != nil {
			fatal("sign: %v", err)
		}
		if err := os.WriteFile(*out, append(signed, '\n'), 0644); err != nil {
			fatal("write manifest: %v", err)
		}
		fmt.Printf("signed manifest written: %s (%d entries)\n", *out, len(m.Entries))
	case "verify":
		fs := flag.NewFlagSet("verify", flag.ExitOnError)
		pubPath := fs.String("pub", "", "public key path")
		manifestPath := fs.String("manifest", "", "signed manifest path")
		botRoot := fs.String("bot-root", ".", "bot directory")
		panelRoot := fs.String("panel-root", "", "panel directory (optional)")
		panelWarnOnly := fs.Bool("panel-warn-only", false, "panel mismatches warn, bot mismatches fail")
		fs.Parse(os.Args[2:])
		if *pubPath == "" || *manifestPath == "" {
			fatal("verify needs -pub and -manifest")
		}
		pub, err := integrity.LoadPublicKey(*pubPath)
		if err != nil {
			fatal("public key: %v", err)
		}
		data, err := os.ReadFile(*manifestPath)
		if err != nil {
			fatal("manifest: %v", err)
		}
		m, err := integrity.ParseAndVerify(data, pub)
		if err != nil {
			fatal("INTEGRITY FAILURE: %v", err)
		}
		roots := map[string]string{"bot": *botRoot}
		if *panelRoot != "" {
			roots["panel"] = *panelRoot
		}
		failed := false
		for _, mm := range m.VerifyFiles(roots) {
			if mm.Entry.Kind == "panel" && *panelWarnOnly {
				fmt.Printf("WARNING panel integrity: %s (%s)\n", mm.Entry.Path, mm.Reason)
				continue
			}
			fmt.Printf("INTEGRITY FAILURE: %s/%s (%s)\n", mm.Entry.Kind, mm.Entry.Path, mm.Reason)
			failed = true
		}
		if failed {
			os.Exit(1)
		}
		fmt.Printf("integrity OK (%d entries, signed %s)\n", len(m.Entries), m.Created.Format("2006-01-02 15:04 UTC"))
	default:
		fatal("unknown command %q", os.Args[1])
	}
}
