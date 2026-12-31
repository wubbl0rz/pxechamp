<div align="center" width="100%">
    <img src="splash/flocke.webp" width="290" alt="Flocke, a woman with short silver hair and a black bomber jacket, a blue network cable over her shoulder" />
</div>

<div align="center" width="100%">
    <h1>PXEChamp</h1>
    <p><b>Better than a USB stick. Because it is not one.</b></p>
    <p>PXE boot made simple, with extras. Install any PC over the network, right from your browser. Written in Go 🐹 (not in Rust 🦀).</p>
    <a target="_blank" href="https://github.com/wubbl0rz/pxechamp/releases"><img src="https://img.shields.io/github/v/release/wubbl0rz/pxechamp?display_name=tag&include_prereleases" /></a>
    <a target="_blank" href="https://wubbl0rz.github.io/pxechamp/demo/"><img src="https://img.shields.io/badge/demo-try%20it%20live-e8b020" /></a>
    <a target="_blank" href="https://github.com/wubbl0rz/pxechamp/pkgs/container/pxechamp"><img src="https://img.shields.io/badge/docker-ghcr.io-2496ED?logo=docker&logoColor=white" /></a>
    <a href="#-installation"><img src="https://img.shields.io/badge/deb-apt%20repo-A81D33?logo=debian" /></a>
    <a href="#-installation"><img src="https://img.shields.io/badge/rpm-dnf%20repo-51A2DA?logo=fedora" /></a>
    <a href="#-installation"><img src="https://img.shields.io/badge/Raspberry%20Pi-ready-A22846?logo=raspberrypi&logoColor=white" /></a>
    <a target="_blank" href="https://github.com/wubbl0rz/pxechamp/blob/master/LICENSE"><img src="https://img.shields.io/github/license/wubbl0rz/pxechamp" /></a>
    <p><a href="README.md">English</a> · Deutsch</p>
</div>

<p align="center">
  <br>
  <img src="assets/teaser.gif" width="820" alt="Pick a system for a PC in the browser, watch its screen while Proxmox VE is installed, no USB stick needed">
  <br>
  <b><a href="https://wubbl0rz.github.io/pxechamp/demo/">Demo direkt im Browser ausprobieren</a></b>
</p>

## ✨ Warum PXEChamp?

Einen PC neu aufzusetzen läuft meistens so: USB-Stick suchen, ISO herunterladen, auf den Stick schreiben, hinlaufen, Monitor und Tastatur anschließen.
Und beim nächsten Mal ist die ISO veraltet. Ich wollte den Rechner einfach einschalten, ein System auswählen und den Rest vom Schreibtisch aus erledigen.

- Dein Router bleibt, wie er ist. Du musst dort nichts einstellen.
- Rund 60 Images, die sich selbst aktuell halten.
- Der Bildschirm des Rechners live im Browser, mit Tastatur, Maus und Root-Konsole.
- [Quick install](guide/quick-install.md): Debian, Ubuntu Server, AlmaLinux oder Rocky Linux in rund 20 Sekunden auf der Platte.
- [Eigene ISOs](guide/custom.md#your-own-iso): einfach auf die Seite ziehen und booten.
- [Windows 10, 11 und Windows Server](guide/windows.md), mit dem normalen Setup oder vollautomatisch.
- Secure Boot kann bei [vielen Images](guide/entries.md) eingeschaltet bleiben.
- Eine einzige Programmdatei, alles drin. Und sparsam: Ein Raspberry Pi reicht locker.

## 🔧 Was du brauchst

- Einen Linux-Server (x86-64 oder arm64) und ein paar GB Platz für deine Images.

## 📦 Installation

Mit Docker:

```bash
docker run --name pxechamp --network host --restart unless-stopped \
  --cap-drop ALL --cap-add NET_BIND_SERVICE \
  -v pxechamp:/var/lib/pxechamp ghcr.io/wubbl0rz/pxechamp
```

PXEChamp antwortet sofort auf Rechner in deinem Netzwerk. Schalte andere PXE-Server vorher aus.

<details>
<summary>Debian, Ubuntu, Fedora, AlmaLinux, Rocky Linux oder nur das Programm</summary>

### Debian, Ubuntu

```text
sudo curl -fsSLo /etc/apt/keyrings/pxechamp.asc https://wubbl0rz.github.io/pxechamp/pxechamp.asc
sudo tee /etc/apt/sources.list.d/pxechamp.sources <<END
Types: deb
URIs: https://wubbl0rz.github.io/pxechamp/deb/
Suites: ./
Signed-By: /etc/apt/keyrings/pxechamp.asc
END
sudo apt update
sudo apt install pxechamp
```

### Fedora, AlmaLinux, Rocky Linux

```text
sudo tee /etc/yum.repos.d/pxechamp.repo <<END
[pxechamp]
name=PXEChamp
baseurl=https://wubbl0rz.github.io/pxechamp/rpm/
gpgcheck=1
repo_gpgcheck=1
gpgkey=https://wubbl0rz.github.io/pxechamp/pxechamp.asc
END
sudo dnf install pxechamp
```

### Nur das Programm

Du findest es bei den [Releases](https://github.com/wubbl0rz/pxechamp/releases), für amd64 (PC) und arm64 (Raspberry Pi):

```bash
mv pxechamp-*-linux-* pxechamp
chmod +x pxechamp
sudo ./pxechamp serve
```

`pxechamp self-upgrade` holt die neueste Version und prüft ihre Signatur.

</details>

## 🚀 Los geht's

1. Öffne den Link aus dem Log und vergib ein Passwort: `docker logs pxechamp` oder `sudo journalctl -u pxechamp`. Oder öffne `http://SERVER:7930` und gib den Code aus dem Log ein.
2. Klick auf **Images** ➜ **Add image** und such dir aus, was du brauchst.
3. Schalte im UEFI/BIOS des Rechners den [Netzwerk-Boot](guide/machines.md) ein und starte ihn neu.
4. Wähle ein Image, im Boot-Menü oder im Browser unter **Machines**.

## 💿 Diese Images sind dabei

| Kategorie | Images |
|---|---|
| **Linux für Server** | Debian (12, 13, testing, sid), Ubuntu Server (22.04, 24.04, 26.04 LTS und die neueste), AlmaLinux (8, 9, 10), Rocky Linux (8, 9, 10), Oracle Linux 10, Proxmox VE, Proxmox Backup Server, Proxmox Mail Gateway, Proxmox Datacenter Manager, TrueNAS, Home Assistant OS |
| **Linux für den Desktop** | Ubuntu Desktop (26.04 LTS und die neueste), Linux Mint, Fedora (auch Rawhide), openSUSE (Leap, Tumbleweed), KDE neon, CachyOS, EndeavourOS, Manjaro, Bazzite, Nobara, Omarchy |
| **Noch mehr Linux** | Arch Linux, Artix Linux, Alpine Linux, NixOS, Gentoo, Void Linux, Slackware, Tails, Parrot Security, Kali Linux |
| **Windows** | Windows 11 Pro, Windows 10 Pro, Windows Server (2025, 2022, 2019) |
| **BSD** | FreeBSD, OpenBSD, OPNsense |
| **Rettung** | Kaputtes System starten, SystemRescue (auch mit ZFS), Rescuezilla, Clonezilla, Grml, GParted Live, ZFSBootMenu |
| **Werkzeuge** | Hardware-Scan, Hardware-Test, Memtest86+, ShredOS, UEFI Shell, FreeDOS, Netzwerk-Info, netboot.xyz, TempleOS |

## 📖 Doku

```
pxechamp --help             zeigt eine Übersicht
pxechamp BEFEHL --help      erklärt einen Befehl
pxechamp help --guide       zeigt die ganze Anleitung
```

Alles Weitere steht in der [Anleitung](guide/README.md) (auf Englisch). Du findest sie auch in der Weboberfläche unter **Docs**. PXEChamp selbst bauen: [DEVELOPMENT.md](DEVELOPMENT.md).

## Lizenz

GPL-3.0-only, siehe [LICENSE](LICENSE). Was von anderen im Programm steckt: [THIRD-PARTY.md](THIRD-PARTY.md).
