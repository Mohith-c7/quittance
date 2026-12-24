package recipes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

const (
	maxParamsBytes  = 4 << 10
	maxControlPorts = 4
)

// decodeStrict accepts exactly one JSON object with known members. Version 2 of the package also refuses
// duplicate members, invalid UTF-8 and names that differ in case, which version 1 lets through.
func decodeStrict(data []byte, into any) error {
	if len(data) > maxParamsBytes {
		return &ParamError{"params", fmt.Sprintf("longer than %d bytes", maxParamsBytes)}
	}
	// null would silently mean "absent".
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return &ParamError{"params", "not valid JSON"}
		}
		if tok.Kind() == 'n' {
			return &ParamError{"params", "null is not allowed"}
		}
	}
	if err := jsonv2.Unmarshal(data, into, jsonv2.RejectUnknownMembers(true)); err != nil {
		var semantic *jsonv2.SemanticError
		if errors.As(err, &semantic) && semantic.JSONPointer != "" {
			if errors.Is(err, jsonv2.ErrUnknownName) {
				return &ParamError{"params", "unknown member " + strconv.Quote(string(semantic.JSONPointer))}
			}
			return &ParamError{"params", "wrong type at " + strconv.Quote(string(semantic.JSONPointer))}
		}
		return &ParamError{"params", "not a JSON object of the expected form"}
	}
	return nil
}

// encodeCanonical writes the members in the order of the struct, without spaces and without escaping
// characters for HTML. Case fingerprints depend on every byte, so a golden test pins the result.
func encodeCanonical(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("recipes: encode parameters: %w", err)
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func checkPort(field string, port int) error {
	if port < 1 || port > 65535 {
		return &ParamError{field, "must be between 1 and 65535"}
	}
	return nil
}

// normaliseControlPorts fills in the default, removes the checked port and sorts. An empty list, unlike an
// absent one, means no control ports.
func normaliseControlPorts(ports *[]int, checked int) ([]int, error) {
	given := []int{443, 80}
	if ports != nil {
		given = *ports
	}
	if len(given) > maxControlPorts {
		return nil, &ParamError{"controlPorts", fmt.Sprintf("at most %d ports", maxControlPorts)}
	}
	out := []int{}
	for i, p := range given {
		if err := checkPort("controlPorts", p); err != nil {
			return nil, err
		}
		if slices.Contains(given[:i], p) {
			return nil, &ParamError{"controlPorts", "a port is listed twice"}
		}
		if p != checked {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}

// checkTarget accepts normalised host names only. An IP address is never a target: ownership is proven for
// names.
func checkTarget(field, target string) error {
	if _, err := netip.ParseAddr(target); err == nil {
		return &ParamError{field, "must be a host name, not an IP address"}
	}
	if !netguard.ValidHostname(target) {
		return &ParamError{field, "must be a host name in lowercase A-label form without a trailing dot"}
	}
	return nil
}

func splitHostPort(s string) (string, uint16, error) {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return "", 0, errors.New("must be host:port")
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", 0, errors.New("must have a port between 1 and 65535")
	}
	if _, err := netip.ParseAddr(host); err != nil && !netguard.ValidHostname(host) {
		return "", 0, errors.New("must have a valid host name or IP address")
	}
	return host, uint16(n), nil
}

func hexSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
