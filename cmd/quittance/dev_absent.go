//go:build !dev

package main

import "github.com/Mohith-c7/quittance/internal/config"

// devCommands is empty: the embedded database is not part of production binaries.
func devCommands() []command { return nil }

// allowPrivilegedRole cannot be enabled in production binaries, whatever the environment says.
func allowPrivilegedRole(config.Getenv) bool { return false }
