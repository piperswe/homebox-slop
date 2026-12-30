package ai

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// Problem names one rejected setting for the owner page. It unwraps to the
// stable sentinel, so status codes, audit codes and errors.Is are unchanged.
//
// Redaction contract: Code comes from problems below. Path holds only
// generated indices, fixed field names and feature names checked against
// Requirements. Params holds only the names in problemParams with numbers or
// fixed words produced here. Nothing a caller submitted is ever interpolated.
type Problem struct {
	Code   string
	Path   string
	Params map[string]string
	base   error
}

// problems maps each code to its fixed sentence.
var problems = map[string]string{
	"settings.too_many":             "There are too many connections or profiles.",
	"limits.negative":               "A spending amount cannot be negative.",
	"limits.warning_above_cap":      "The spending warning must not be above the monthly spending limit.",
	"connection.id":                 "Two connections have the same ID.",
	"connection.name":               "A connection needs a name of at most 256 characters.",
	"connection.timeout":            "The connection timeout is outside the allowed range.",
	"connection.attempts":           "The number of attempts is outside the allowed range.",
	"connection.concurrency":        "The number of simultaneous requests is outside the allowed range.",
	"connection.models":             "The allowed or blocked model list has an invalid entry.",
	"connection.provider":           "This provider is not available.",
	"connection.endpoint":           "The address is not valid for this provider.",
	"connection.endpoint.scheme":    "The address must start with https://.",
	"connection.endpoint.http":      "An http:// address is only accepted for a local connection. Use https:// or the local network option.",
	"connection.endpoint.slash":     "The address must not end with a slash.",
	"connection.endpoint.query":     "The address must not contain ?, #, % or a backslash.",
	"connection.endpoint.user":      "The address must not contain a user name or password.",
	"connection.endpoint.host":      "The address has an invalid host name, port or path.",
	"connection.endpoint.private":   "A private or loopback address needs the local network option.",
	"connection.endpoint.public":    "A local connection needs a private or loopback address.",
	"connection.account":            "The account ID must be 32 hexadecimal characters.",
	"connection.source":             "This sign-in method is not available for this provider.",
	"connection.local_unavailable":  "Local network connections are not available on this server.",
	"connection.price":              "A price is missing, negative or too large.",
	"connection.destination_locked": "The provider, address and sign-in method of a saved connection cannot be changed.",
	"connection.in_use":             "A connection you removed is still used by published settings.",
	"connection.disabled":           "This connection is disabled.",
	"profile.id":                    "Two profiles have the same ID.",
	"profile.name":                  "A profile needs a name of at most 256 characters.",
	"profile.connection":            "The profile's connection no longer exists.",
	"profile.model":                 "A profile needs a model ID.",
	"profile.model_not_allowed":     "The connection's allowed or blocked model list excludes this model.",
	"profile.model_unsupported":     "This provider does not offer this model for this use.",
	"profile.connection_disabled":   "The profile's connection is disabled.",
	"profile.operation":             "The provider does not support this use.",
	"profile.range":                 "A profile setting is outside the allowed range.",
	"profile.too_long":              "A profile setting is too long.",
	"profile.joint":                 "Joint text and image input needs text search over images.",
	"profile.reasoning":             "The reasoning effort is not one of the choices.",
	"profile.output_mode":           "The output format is not one of the choices.",
	"profile.format":                "The provider does not offer this request format for this use.",
	"profile.unknown_option":        "The profile has a setting that does not apply to its use.",
	"assignment.unknown_feature":    "The settings name a feature that does not exist.",
	"assignment.mode":               "A feature must be either off or use a profile.",
	"assignment.disabled_data":      "A feature that is off cannot keep a profile or data.",
	"assignment.profile":            "Choose a profile for this feature.",
	"assignment.alternatives":       "This feature cannot have that many additional profiles.",
	"assignment.duplicate_model":    "Two profiles chosen for this feature use the same model.",
	"assignment.operation":          "A chosen profile cannot be used for this feature.",
	"assignment.provider":           "The provider of a chosen profile does not support this feature.",
	"assignment.data":               "The provider of a chosen profile does not accept one of the selected kinds of data.",
	"override.reason":               "A correction needs a reason.",
	"override.value":                "The value does not fit this field.",
	"credential.format":             "The key is empty, too long, or has spaces or line breaks around it.",
	"usage.date":                    "A date must look like 2026-01-31.",
	"usage.range":                   "The first date must not be after the last date.",
	"usage.span":                    "The period must be shorter than 90 days.",
	"usage.member":                  "That member is not known.",
	"compare.count":                 "Choose between two and five profiles to compare.",
	"rollback.unavailable":          "There is no earlier revision to roll back to.",
	"rollback.connection":           "The earlier revision uses a connection that has since been disabled, removed or changed.",
	"test.consent":                  "A test needs your confirmation.",
}

var problemParams = []string{"min", "max", "expects", "option", "revision", "reason", "seconds", "limit", "requests"}

func problem(base error, code, path string, params ...string) *Problem {
	p := &Problem{Code: code, Path: path, base: base}
	for i := 0; i+1 < len(params); i += 2 {
		if p.Params == nil {
			p.Params = map[string]string{}
		}
		p.Params[params[i]] = params[i+1]
	}
	return p
}

// A code with no fixed sentence keeps the sentence of the error it names,
// which then holds only numbers produced here.
func (p *Problem) Error() string {
	if s, ok := problems[p.Code]; ok {
		return s
	}
	return p.base.Error()
}

func (p *Problem) Unwrap() error { return p.base }

// ProblemCode implements validate.Problem.
func (p *Problem) ProblemCode() string { return p.Code }

// ProblemPath implements validate.Problem.
func (p *Problem) ProblemPath() string { return p.Path }

// ProblemParams implements validate.Problem.
func (p *Problem) ProblemParams() map[string]string { return p.Params }

// at places a nested problem under a generated prefix.
func at(prefix string, err error) error {
	var p *Problem
	if !errors.As(err, &p) {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	q := *p
	if q.Path == "" {
		q.Path = prefix
	} else {
		q.Path = prefix + "." + q.Path
	}
	return &q
}

func outside(base error, code, path string, lo, hi int) *Problem {
	return problem(base, code, path, "min", strconv.Itoa(lo), "max", strconv.Itoa(hi))
}

func option(code, name string, lo, hi int) *Problem {
	return problem(ErrInvalid, code, name, "option", name, "min", strconv.Itoa(lo), "max", strconv.Itoa(hi))
}

// endpointProblem only labels a destination that validEndpoint or validHost
// already rejected. It never decides whether a destination is acceptable.
func endpointProblem(g Target, local bool) *Problem {
	if _, ok := reviewedContracts()[g.Provider]; !ok {
		return problem(ErrInvalid, "connection.provider", "provider")
	}
	if g.Source != sourceSecret && g.Source != sourceKeyless || g.Source == sourceKeyless && g.Provider != protocolOpenAI {
		return problem(ErrInvalid, "connection.source", "source")
	}
	if g.Provider == providerWorkers {
		if !accountID.MatchString(g.Account) {
			return problem(ErrInvalid, "connection.account", "account")
		}
		return problem(ErrInvalid, "connection.endpoint", "endpoint")
	}
	if g.Provider != protocolOpenAI {
		return problem(ErrInvalid, "connection.endpoint", "endpoint")
	}
	code := "connection.endpoint.host"
	u, err := url.Parse(g.Endpoint)
	switch {
	case strings.ContainsAny(g.Endpoint, "?#%\\"):
		code = "connection.endpoint.query"
	case err != nil:
	case u.User != nil:
		code = "connection.endpoint.user"
	case u.Scheme == "http" && !local:
		code = "connection.endpoint.http"
	case u.Scheme != "https" && u.Scheme != "http":
		code = "connection.endpoint.scheme"
	case strings.HasSuffix(g.Endpoint, "/"):
		code = "connection.endpoint.slash"
	default:
		if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
			ip = ip.Unmap()
			if private := ip.IsPrivate() || ip.IsLoopback(); private && !local {
				code = "connection.endpoint.private"
			} else if !private && local {
				code = "connection.endpoint.public"
			}
		} else if !local && strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), "localhost") {
			code = "connection.endpoint.private"
		}
	}
	return problem(ErrInvalid, code, "endpoint")
}

// InvalidMember reports a usage filter that is not a member ID.
func InvalidMember() error { return problem(ErrInvalid, "usage.member", "principal") }
