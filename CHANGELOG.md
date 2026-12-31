# Changelog

Every change of PXEChamp, newest first. For users: [RELEASE-NOTES.md](RELEASE-NOTES.md).

## Unreleased

### 🖥️ Machines

| # | New |
|---|---|
| 1 | **Boot from local disk** starts at once on UEFI machines, without waiting for the other network boots of the firmware |

## 0.1.0-beta.3 - 2026-12-31

### 🪟 Windows

| # | New |
|---|---|
| 1 | New image: **Windows Server 2022** |
| 2 | New image: **Windows Server 2019** |
| 3 | Both are a trial for 180 days, with **Setup** and **Unattended** |
| 4 | Windows 10 and 11 in 38 languages |
| 5 | Windows Server in 8 languages |
| 6 | Pick the language when you add the image |
| 7 | **Add language** on the page of a Windows: several languages at the same time |
| 8 | **Unattended** for your own ISO of Windows 10, 11 or Server, thanks to derMiepz |
| 9 | Your own ISO offers all editions that are in it |
| 10 | A switch for Windows 11 on a PC without TPM 2.0. Microsoft does not support that |
| 11 | Windows installs on VirtIO disks, as in Proxmox |
| 12 | VirtIO network cards work, too |
| 13 | The VirtIO drivers come from the Microsoft Update Catalog by themselves |
| 14 | Of several drivers for one card, each Windows gets the one made for it |
| 15 | Windows 10 and older ones keep the drivers of network cards and disks after the setup |
| 16 | The editor for your own answer file has colours |
| 17 | Ctrl+S saves in that editor |
| 18 | Links to unattend.tools and schneegans.de, which make answer files |
| 19 | Your own answer file has its own line on the page of the machine, above System |
| 20 | **Unattended** waits 90 minutes for the new Windows, not 45 |
| 21 | By adding a Windows you accept Microsoft's licence terms |
| 22 | **Unattended** may accept them in the setup for you |

### 🖥️ Machines

| # | New |
|---|---|
| 23 | **Add machine** shows what is in your network, thanks to thakilla |
| 24 | Name a machine and pick its next boot before it has ever booted from PXEChamp |
| 25 | For a machine that is off, type its MAC |
| 26 | Likely PCs come first in **Add machine** |
| 27 | PXEChamp looks for machines every 10 minutes |
| 28 | While **Add machine** is open, it looks every 30 seconds |
| 29 | **Automatic scan** in the settings changes how often, or turns it off |
| 30 | **Select** ticks several machines |
| 31 | Pick the next boot of all of them at once |
| 32 | **Wake up** for all of them at once |
| 33 | **Delete** for all of them at once |
| 34 | Click a column to sort the machines |
| 35 | The last boot is on top |
| 36 | On a phone, pick from a list how to sort |
| 37 | **Turn on** is called **Wake up** |
| 38 | **Wake up** is there at once for a machine without a connection, not after 5 minutes |
| 39 | In the boot menu the button beside **Next boot** is called **Start** and starts the image at once |
| 40 | **Next boot** has Hardware scan and Hardware test under one heading, **Hardware** |
| 41 | Hardware scan and Quick install tell the serial numbers of the disks |
| 42 | They also tell what is on the disks |
| 43 | Fixed: a deleted machine came back with its old installation |
| 44 | A machine can't be deleted while an installation runs on it |
| 45 | **Undo** in the message after a next boot was picked, for one or several machines |
| 46 | **Next boot** offers Quick install only when it has a system |
| 47 | Fixed: the first click on the arrows of **Next boot** did not open the list |

### 🧪 Zero touch (experimental)

| # | New |
|---|---|
| 48 | Install one or several machines with no question at them |
| 49 | It is off until you turn it on in the settings |
| 50 | It works with Quick install and Windows Unattended |
| 51 | You answer beforehand and see which disks get erased |
| 52 | Before it erases, the machine counts down 30 seconds in big digits |
| 53 | Any key at the machine or **Cancel** on its page stops it |
| 54 | It counts for one start |
| 55 | It ends after 24 hours, or after the time you set |
| 56 | The list shows how far each machine is |

### 📺 Screen and page of a machine

| # | New |
|---|---|
| 57 | **Keys** for a desktop: Ctrl+Alt+Del, Alt+Tab, Alt+F4, the Windows key, Ctrl+Alt+F1 to F6 |
| 58 | **Keys** for Windows Setup: Shift+F10 |
| 59 | While a system starts, a bar shows until its screen comes |
| 60 | **Last boot**, **Log** is always there |
| 61 | It has **PXEChamp**, **System** and **Scripts**, and greys out what is empty |
| 62 | The tab is in the address, so a reload keeps it |
| 63 | **Quick install** lights up when it has news, the page no longer changes to it by itself |
| 64 | A machine that is turned off in its boot menu loses its screen after half a minute |
| 65 | Fixed: the page jumped between **Screen** and **Unattended** or **Quick install** every 2 seconds, thanks to derMiepz |
| 66 | Fixed: the boot menu was not on **Screen** after an image was started before |
| 67 | Fixed: there "No connection" came and went each second |
| 68 | Fixed: after a key in the boot menu the screen was gone |
| 69 | Fixed: the words over a screen that is gone jumped at each refresh |

### ⚡ Quick install

| # | New |
|---|---|
| 70 | At the end, the page of the machine says how the post-install scripts went |
| 71 | A click opens the log, with the output of a script that failed |
| 72 | Set the time zone under **Defaults**, for Windows Unattended, too |
| 73 | The random password is hidden until you click the eye |
| 74 | A button copies the random password |
| 75 | PXEChamp forgets it 5 minutes after the installation, with Windows, too |

### 🎨 Look and feel

| # | New |
|---|---|
| 76 | Ctrl+K, or its button at the top right: pages, machines, images, settings, the guide |
| 77 | It also adds a machine or an image |
| 78 | It picks the next boot, wakes a machine up and opens its console |
| 79 | New theme: **Monokai** |
| 80 | New theme: **Windows 98** |
| 81 | New theme: **Cats** |
| 82 | New picture for the boot menu: **Cats** |
| 83 | Your own theme: a CSS file in `custom/themes/` |
| 84 | **Discard changes** is in the box **Server** of the settings, too |
| 85 | **Save** is at the same place in every box with several fields |
| 86 | Downloads and uploads show their speed in MB/s |
| 87 | The upgrade of PXEChamp shows how far it is |
| 88 | The editors open with their colours at once, also on a slow line |
| 89 | Fixed: the settings sometimes had another theme than the chosen one |
| 90 | Fixed: some uploaded pictures were not shown in the boot menu |
| 91 | Fixed: a coloured frame around a full screen in the theme Weeb |

### 💿 Images and repairs

| # | New |
|---|---|
| 92 | New image: **TempleOS**, only with BIOS |
| 93 | It is TinkerOS, a TempleOS that is still alive, with Doom on it |
| 94 | Rename your own ISO at the top of its page, with the pencil |
| 95 | An ISO for ARM computers: the page says that ARM is not supported |
| 96 | Fixed: Fedora Workstation for ARM was offered as if it could start |
| 97 | Fixed: the installers of Debian and Kali hung when IPv6 leads nowhere, thanks to quitesmol274 |
| 98 | Fixed: a broken or harmful ISO could take gigabytes of memory |

### 🛠️ For tinkerers

| # | New |
|---|---|
| 99 | `pxechamp completion --install`: commands, options and images with Tab in bash, zsh and fish |
| 100 | `pxechamp check ./my-linux/` checks an image plugin in any folder |
| 101 | `--watch` checks it again at each save |
| 102 | Options count behind the arguments, too: `pxechamp check ./my-linux/ --data DIR` |
| 103 | `pxechamp check` says in which folder it looked and how many image plugins are there |
| 104 | It shows what `resolve.js` logs |
| 105 | `pxechamp check` and the web UI warn when a script starts a file that is not there |
| 106 | "Your folder has the name of a built-in image" says so in plain words |
| 107 | The example for a Windows PE is the folder `winpe.example`, rename it to `winpe` to use it |
| 108 | A folder `winpe` that you have already stays as it is |
| 109 | It has a `resolve.js.example` for a `boot.wim` on your own web server |

### 📖 Around it

| # | New |
|---|---|
| 110 | CONTRIBUTING.md: how to help, and say which AI model has helped |
| 111 | A template for pull requests asks for the same |
| 112 | The container has a title, a description and a licence as labels |
| 113 | Demo: Windows Unattended can be played through, also for several machines at once |
| 114 | Demo: every page opens by its address |

## 0.1.0-beta.2 - 2026-12-29

- Downloads are up to three times faster on a Raspberry Pi 4 and other CPUs without instructions for AES.
- An image is ready as soon as its own files are on the disk. Before, it waited for the downloads beside it, too.
- Images that come as `.tar.xz` unpack faster.
- The files of an ISO are written to the disk once, while it downloads: Fedora, AlmaLinux, Rocky Linux, Nobara, Parrot and others
  are ready sooner, above all on a microSD card.
- Downloads of AlmaLinux show how far they are, and go on after a break.
- **Paste** on the tab **Screen**, or Ctrl+Shift+V, types a text on the machine: on a text console, on a desktop and in
  Windows Setup.
- Start a broken system: the menu comes also when the firmware has no HTTP boot, with Secure Boot from the second try
  on. The monitor says what it is doing.
- New image: Kali Linux, its graphical and its text installer.
- New image: FreeDOS, for flash tools that need DOS. Only with BIOS. Drop your files on its page, and they are there in DOS, no USB
  stick needed.
- Your own ISO can be a FreeBSD or an OPNsense, too.
- Images, Windows: your own drivers. Add a .cab, a .zip or a folder. It shows what each driver is for, and why
  Windows cannot use it.
- The boot menu comes up faster with UEFI: iPXE no longer sets the same video mode twice for the splash picture, and
  the server paints that picture as soon as a machine loads the menu.
- With BIOS, the boot menu answers at once to keys from the browser.
- **Unpack** for a ZIP or a TAR on the page of the UEFI Shell: it shows first which files come out of it. **Delete all files** empties
  the page.
- Windows drivers: the page says how many models a driver fits.
- The log has a link for the first setup, so nobody has to type the setup code.
- The log and the table of `pxechamp check` say `image` instead of `entry`: `image=debian-trixie`.
- `pxechamp serve --daemon` runs in the background, `pxechamp stop` ends it.
- At the first start `pxechamp serve` says which folder has the images and settings.
- The first line of the log has the version, the commit, the build time and the version of Go.
- The web UI says when a new version of PXEChamp is out, and upgrades it
  from the settings. With a package or a container it shows the command. **Look now** looks at once.
- The page of a machine shows its last 5 hardware tests, and what got worse.
- Each start of a machine keeps its log: click it in **History**. **Keep logs for** in the settings says how long.
- Images of your own can be a Windows PE: `${server}/client/wimboot` is wimboot, and `boot.wim` is all that you need.
- Images of your own: two more examples, `talos` for Talos Linux, a project on GitHub with checksums, and `winpe` for a Windows PE of
  your own. They come to who still has the first one, too.
- Images of your own: `http.signed` in a `resolve.js` checks signatures of OpenPGP, signify and minisign. `http.signify` stays for
  images that have it.
- Images of your own: the example `tinycore` explains each line, and the guide says what `resolve()` gives back. A login in an
  address, `https://user:password@host/file`, also goes on after a redirect on the same server, and shows in no log and no error.
- When an EFI program of an image with a `script` ends, the boot menu is back. Before, the next image in the menu started.
- New image: Home Assistant OS. It only asks for the disk, at its screen, and needs UEFI with Secure Boot off.
- The browser extension Dark Reader leaves the web UI alone, which has a dark mode of its own.
- Quick install: post-install scripts get variables such as `DISTRO` and `PKG_MANAGER`. A new script lists them, with an example to uncomment.
- Quick install tells what is in the machine, too: see **Hardware** on its page. Nothing needs to be installed for it.
- New image: Hardware scan. It shows what is in the machine, on its screen and under **Hardware** on its page, and needs only 1 GB of RAM.
  It replaces **Info only** of the hardware test. Add it under **Images**, **Hardware**.
- Ctrl+S saves a post-install script and the notes of a machine.
- New theme Weeb, with Pixie and her friends, and the splash picture Weeb.
- The settings show the log of the server.
- The settings are in order: **Logs** has all about logs, **About** the version and the look for new ones. Both save at once.
- Quick install: the page of a machine says which post-install scripts failed, with their output.
- Windows 11 Pro, 10 Pro and Server 2025 have two choices in the boot menu and as next boot: **Setup** and **Unattended**.
  Unattended installs Windows by itself after a click on the page of the machine. The ID of the image alone still starts the setup.
- Images, Windows: your own `autounattend.xml`, and defaults for Unattended.
- **Reboot** on the page of a machine also works while Windows Setup runs.
- The page **Clients** is called **Machines** now. Its addresses and the API stay. Buttons say **Delete** instead of **Remove**.
- The page **Install** is called **Quick install** now, in the bar only **Quick**. Its address stays `/install`.
- When a Linux shows no screen, the page of the machine says that it may have no driver for the network card. For Debian it says
  so after 2 minutes instead of 5.
- Clonezilla updates again: its site lets no programs in any more, so the checksums come from another server of its makers.
- With BIOS, some virtual machines did not get from the boot menu to their disk.
- Many tabs of the web UI: the seventh no longer stays empty.

## 0.1.0-beta.1 - 2026-12-27

- First release.
