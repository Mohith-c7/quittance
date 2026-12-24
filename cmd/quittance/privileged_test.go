//go:build !dev

package main

import "testing"

func TestPrivilegeCheckCannotBeDisabledInProductionBinaries(t *testing.T) {
	if allowPrivilegedRole(func(string) string { return "true" }) {
		t.Error("an environment variable disabled the check")
	}
}
