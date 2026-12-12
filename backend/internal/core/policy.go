package core

import (
	"fmt"
	"net/netip"
)

const (
	Pass        = "pass"
	Violation   = "violation"
	Unknown     = "unknown"
	Unsupported = "unsupported"
)

var Policies = []Policy{
	{"S3-01", "1.0", "Public access protection disabled", "HIGH", "Enable public access block", "Enable all four bucket public access block settings."},
	{"IAM-01", "1.0", "Unrestricted IAM permissions", "CRITICAL", "Remove wildcard grant", "Remove unconditional Allow * on all resources."},
	{"NET-01", "1.0", "Administrative port exposed", "CRITICAL", "Remove public admin rules", "Remove world-accessible SSH and RDP ingress rules."},
	{"LOG-01", "1.0", "Audit logging disabled or changed", "HIGH", "Restore audit baseline", "Restore the approved trail destination and logging state."},
	{"ENC-01", "1.0", "Required encryption missing", "MEDIUM", "Enable encryption", "Enable the required encryption baseline."},
	{"TAG-01", "1.0", "Security owner missing", "LOW", "Assign triage owner", "Assign the sandbox security team for ownership review."},
}

func check(value *bool, evidence string) (string, string) {
	if value == nil {
		return "", Unknown
	}
	if !*value {
		return evidence, Violation
	}
	return "", Pass
}
func grant(s Statement) bool {
	return s.Effect == "Allow" && s.Action == "*" && s.Resource == "*" && !s.Conditional
}
func public(rule Rule) (bool, bool) {
	p, err := netip.ParsePrefix(rule.CIDR)
	if err != nil {
		return false, false
	}
	if rule.Protocol == "-1" {
		return p.Bits() == 0, true
	}
	if rule.Protocol != "tcp" && rule.Protocol != "udp" {
		return false, false
	}
	if rule.From < 0 || rule.To > 65535 || rule.To < rule.From {
		return false, false
	}
	return p.Bits() == 0 && rule.Protocol == "tcp" && ((rule.From <= 22 && rule.To >= 22) || (rule.From <= 3389 && rule.To >= 3389)), true
}
func Evaluate(p Policy, r Resource) (string, string) {
	switch p {
	case Policies[0]:
		if r.Kind == "bucket" {
			return check(r.PublicBlock, "Bucket public access block is incomplete.")
		}
	case Policies[1]:
		if r.Kind != "policy" {
			break
		}
		if r.Statements == nil {
			return "", Unknown
		}
		found := false
		for _, s := range r.Statements {
			if s.Conditional || s.Effect != "Allow" || s.Action == "" || s.Resource == "" {
				return "", Unknown
			}
			found = found || grant(s)
		}
		if found {
			return "An unconditional Allow statement grants * on *.", Violation
		}
		return "", Pass
	case Policies[2]:
		if r.Kind != "group" {
			break
		}
		if r.Ingress == nil {
			return "", Unknown
		}
		evidence := ""
		for _, rule := range r.Ingress {
			exposed, known := public(rule)
			if !known {
				return "", Unknown
			}
			if exposed {
				evidence = fmt.Sprintf("%s admits administrative traffic (%s, ports %d–%d).", rule.CIDR, rule.Protocol, rule.From, rule.To)
			}
		}
		if evidence != "" {
			return evidence, Violation
		}
		return "", Pass
	case Policies[3]:
		if r.Kind == "trail" {
			return check(r.Logging, "Logging or destination does not match the approved trail baseline.")
		}
	case Policies[4]:
		if r.Kind == "bucket" || r.Kind == "volume" {
			return check(r.Encrypted, "Required encryption baseline is absent.")
		}
	case Policies[5]:
		switch r.Kind {
		case "bucket", "policy", "group", "trail", "volume":
			if r.Owner == "" {
				return "No security owner is assigned.", Violation
			}
			if r.Owner == "unknown" {
				return "", Unknown
			}
			return "", Pass
		}
	}
	return "", Unsupported
}

type Synthetic struct{}

func (Synthetic) Correction(r Resource, p Policy) (Resource, error) {
	if _, v := Evaluate(p, r); !r.InScope || v != Violation {
		return r, ErrUnknown
	}
	yes := true
	switch p {
	case Policies[0]:
		r.PublicBlock = &yes
	case Policies[1]:
		clean := []Statement{}
		for _, s := range r.Statements {
			if !grant(s) {
				clean = append(clean, s)
			}
		}
		r.Statements = clean
	case Policies[2]:
		clean := []Rule{}
		for _, rule := range r.Ingress {
			if exposed, _ := public(rule); !exposed {
				clean = append(clean, rule)
			}
		}
		r.Ingress = clean
	case Policies[3]:
		r.Logging = &yes
	case Policies[4]:
		r.Encrypted = &yes
	case Policies[5]:
		r.Owner = "security-triage"
	default:
		return r, ErrInvalid
	}
	return r, nil
}
