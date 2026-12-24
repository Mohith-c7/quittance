package cases

import "github.com/Mohith-c7/quittance/internal/recipes/netguard"

func relax(g *netguard.Guard) *netguard.Guard { return g.WithHooksForTest(netguard.HooksForTest{}) }
