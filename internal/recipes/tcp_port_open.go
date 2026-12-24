package recipes

import (
	"context"
	"net/netip"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// tcpPortOpenV1 observes whether a TCP port accepts connections (recipes.md, section 3).
type tcpPortOpenV1 struct{}

type tcpPortOpenParams struct {
	Port         int   `json:"port"`
	ControlPorts []int `json:"controlPorts"`
}

func (tcpPortOpenV1) ID() string   { return "tcp.port_open" }
func (tcpPortOpenV1) Version() int { return 1 }

func (tcpPortOpenV1) parse(data []byte) (tcpPortOpenParams, error) {
	var raw struct {
		Port         *int   `json:"port"`
		ControlPorts *[]int `json:"controlPorts"`
	}
	if err := decodeStrict(data, &raw); err != nil {
		return tcpPortOpenParams{}, err
	}
	if raw.Port == nil {
		return tcpPortOpenParams{}, &ParamError{"port", "is required"}
	}
	if err := checkPort("port", *raw.Port); err != nil {
		return tcpPortOpenParams{}, err
	}
	control, err := normaliseControlPorts(raw.ControlPorts, *raw.Port)
	if err != nil {
		return tcpPortOpenParams{}, err
	}
	return tcpPortOpenParams{Port: *raw.Port, ControlPorts: control}, nil
}

func (r tcpPortOpenV1) CanonicalParams(params []byte) ([]byte, error) {
	p, err := r.parse(params)
	if err != nil {
		return nil, err
	}
	return encodeCanonical(p)
}

func (r tcpPortOpenV1) Run(ctx context.Context, env *Env, target string, params []byte) (Result, error) {
	p, err := r.parse(params)
	if err != nil {
		return Result{}, err
	}
	if err := checkTarget("target", target); err != nil {
		return Result{}, err
	}
	return env.run(ctx, func(ctx context.Context, res *Result) {
		env.checkAddresses(ctx, res, target, p.Port, p.ControlPorts, func(ctx context.Context, addr netip.AddrPort) probeResult {
			failure, timedOut, ok := env.connect(ctx, addr)
			switch {
			case ok:
				return probeResult{outcome: Exposed, reason: ReasonConnectionAccepted}
			case timedOut:
				return probeResult{connectTimedOut: true}
			case failure == netguard.DialRefused:
				return probeResult{outcome: NotExposed, reason: ReasonConnectionRefused}
			case failure == netguard.DialUnreachable:
				return probeResult{outcome: Inconclusive, reason: ReasonHostUnreachable}
			case failure == netguard.DialNoFamily:
				return probeResult{outcome: Inconclusive, reason: ReasonAddressFamilyUnavailable}
			}
			return probeResult{outcome: Inconclusive, reason: ReasonVantageError}
		})
	}), nil
}
