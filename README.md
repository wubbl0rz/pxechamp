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
    <a href="#-install"><img src="https://img.shields.io/badge/deb-apt%20repo-A81D33?logo=debian" /></a>
    <a href="#-install"><img src="https://img.shields.io/badge/rpm-dnf%20repo-51A2DA?logo=fedora" /></a>
    <a href="#-install"><img src="https://img.shields.io/badge/Raspberry%20Pi-ready-A22846?logo=raspberrypi&logoColor=white" /></a>
    <a target="_blank" href="https://github.com/wubbl0rz/pxechamp/blob/master/LICENSE"><img src="https://img.shields.io/github/license/wubbl0rz/pxechamp" /></a>
    <p>English · <a href="README.de.md">Deutsch</a></p>
</div>

<p align="center">
  <br>
  <img src="assets/teaser.gif" width="820" alt="Pick a system for a PC in the browser, watch its screen while Proxmox VE is installed, no USB stick needed">
  <br>
  <b><a href="https://wubbl0rz.github.io/pxechamp/demo/">Try the demo in your browser</a></b>
</p>

## ❄️ This fork

A smaller PXEChamp for networks of NixOS machines, with Flocke as its mascot. Built with `-tags slim`, it has no Windows, no Quick install and no
installers of other distributions, and opens no port for a Windows share. NixOS, the rescue systems and the tools stay, and so do your
[own ISOs](guide/custom.md#your-own-iso) and [image plugins](guide/custom.md#image-plugins). The list is in
[`internal/server/slim.go`](internal/server/slim.go).

```nix
{
  imports = [ inputs.pxechamp.nixosModules.default ];
  services.pxechamp = {
    enable = true;
    interface = "eth0";
    openFirewall = true;
  };
}
```

Without the tag it is the original program. The rest of this page is about that one.

## ✨ Why PXEChamp?

Installing a PC usually means: find a USB stick, download an ISO, write it, carry it over, plug in a monitor and a keyboard. 
And next time the ISO is old. I wanted to turn on a machine, pick a system and do the rest from my desk.

- Your router stays as it is. Nothing to set up there.
- About 60 images that keep themselves up to date.
- See the screen of the machine live in your browser with keyboard, mouse and a root console.
- [Quick install](guide/quick-install.md): Debian, Ubuntu Server, AlmaLinux or Rocky Linux on the disk in about 20 seconds.
- Your [own ISOs](guide/custom.md#your-own-iso): drop them on the page and boot them.
- [Windows 10, 11 and Windows Server](guide/windows.md) with setup or fully unattended.
- Secure Boot can stay on for [many images](guide/entries.md).
- One binary, everything included. Low resource usage: a Raspberry Pi is more than enough.

## 🔧 Prerequisites

- A Linux server (x86-64 or arm64) and a few GB for your images.

## 📦 Install

With Docker:

```bash
docker run --name pxechamp --network host --restart unless-stopped \
  --cap-drop ALL --cap-add NET_BIND_SERVICE \
  -v pxechamp:/var/lib/pxechamp ghcr.io/wubbl0rz/pxechamp
```

It answers machines in your network right away. Turn off any other PXE server first.

<details>
<summary>Debian, Ubuntu, Fedora, AlmaLinux, Rocky Linux or only the program</summary>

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

### Only the program

Get it from the [releases](https://github.com/wubbl0rz/pxechamp/releases) for amd64 (PC) and arm64 (Raspberry Pi):

```bash
mv pxechamp-*-linux-* pxechamp
chmod +x pxechamp
sudo ./pxechamp serve
```

`pxechamp self-upgrade` gets the newest version and checks its signature.

</details>

## 🚀 Getting started

1. Open the link in the log and set a password: `docker logs pxechamp` or `sudo journalctl -u pxechamp`. Or open `http://SERVER:7930` and enter the code from the log.
2. Click **Images** ➜ **Add image** and pick what you want.
3. Turn on [network boot](guide/machines.md) in the UEFI/BIOS setup of the machine and restart it.
4. Pick an image in the boot menu or under **Machines** in your browser.

## 💿 Included images

| Category | Images |
|---|---|
| **Linux servers** | Debian (12, 13, testing, sid), Ubuntu Server (22.04, 24.04, 26.04 LTS and the newest), AlmaLinux (8, 9, 10), Rocky Linux (8, 9, 10), Oracle Linux 10, Proxmox VE, Proxmox Backup Server, Proxmox Mail Gateway, Proxmox Datacenter Manager, TrueNAS, Home Assistant OS |
| **Linux desktops** | Ubuntu Desktop (26.04 LTS and the newest), Linux Mint, Fedora (also Rawhide), openSUSE (Leap, Tumbleweed), KDE neon, CachyOS, EndeavourOS, Manjaro, Bazzite, Nobara, Omarchy |
| **More Linux** | Arch Linux, Artix Linux, Alpine Linux, NixOS, Gentoo, Void Linux, Slackware, Tails, Parrot Security, Kali Linux |
| **Windows** | Windows 11 Pro, Windows 10 Pro, Windows Server (2025, 2022, 2019) |
| **BSD** | FreeBSD, OpenBSD, OPNsense |
| **Rescue** | Start a broken system, SystemRescue (also with ZFS), Rescuezilla, Clonezilla, Grml, GParted Live, ZFSBootMenu |
| **Tools** | Hardware scan, Hardware test, Memtest86+, ShredOS, UEFI Shell, FreeDOS, Network info, netboot.xyz, TempleOS |

## 📖 Docs

```
Run pxechamp --help for an overview.
Run pxechamp COMMAND --help for details.
Run pxechamp help --guide for the whole guide.
```

See the [guide](guide/README.md). It is also in the web UI under **Docs**. To build PXEChamp yourself: [DEVELOPMENT.md](DEVELOPMENT.md).

## Licence

GPL-3.0-only, see [LICENSE](LICENSE). What the binary contains from others: [THIRD-PARTY.md](THIRD-PARTY.md).
