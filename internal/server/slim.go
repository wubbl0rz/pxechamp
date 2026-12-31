//go:build slim

package server

import "slices"

// slim: a build for a network of NixOS machines (-tags slim, nix/package.nix). It has only the images below, no Windows
// and no Quick install. The code of the others stays in the program, so that the fork merges with the original.
const slim = true

// kept are the built-in images of a slim build. Everything else still comes as an ISO or an image plugin.
var kept = []string{
	"clonezilla", "gparted", "hwtest", "local", "memtest", "netbootxyz", "netinfo", "nixos", "shredos",
	"start-system", "systemrescue", "systemrescue-zfs", "uefi-shell", "zfsbootmenu",
}

func isKept(id string) bool { return slices.Contains(kept, id) }

// exampleWanted: whether plugins/NAME is copied into the data folder.
func exampleWanted(string) bool { return false }
