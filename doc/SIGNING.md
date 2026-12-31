# Commit signing / Commit-aláírás / Semnarea commiturilor

## English

YnM-Go commits are signed with SSH keys. Configure Git with a dedicated
Ed25519 signing key, use `markus@ynm.hu` as the commit email, and register
only the public key as a **Signing Key** on GitHub and Forgejo. Never commit
or share the private key.

```bash
git config --global user.name "Markus Lajos"
git config --global user.email "markus@ynm.hu"
git config --global gpg.format ssh
git config --global user.signingkey ~/.ssh/ynm_git_signing_ed25519.pub
git config --global commit.gpgsign true
git config --global tag.gpgsign true
```

Current public signing-key fingerprints:

- YnM Muse: `SHA256:Kke15OX05I20ax1AsKq0XUaKceu+lViXfdZY7K/9A+0`
- YnM CT105: `SHA256:Jay4isnz1e+kK8yxdqY4ag4i+rkCDGnCKOGpDvt91/E`

## Magyar

Az YnM-Go commitok SSH-kulccsal vannak aláírva. A Githez külön Ed25519
aláírókulcsot kell használni, a commit e-mail címe `markus@ynm.hu`, és csak a
nyilvános kulcsot szabad **Signing Key** típussal regisztrálni GitHubon és
Forgejón. A privát kulcsot tilos commitolni vagy megosztani.

## Română

Commiturile YnM-Go sunt semnate cu chei SSH. Git trebuie configurat cu o
cheie Ed25519 dedicată semnării, adresa de e-mail a commitului este
`markus@ynm.hu`, iar pe GitHub și Forgejo se înregistrează numai cheia
publică, ca **Signing Key**. Cheia privată nu trebuie inclusă în repository
și nu trebuie partajată.
