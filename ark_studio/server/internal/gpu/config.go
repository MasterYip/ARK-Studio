// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package gpu ports ARK's vendored gpu_server_probe package byte for byte.
//
// config.go ports vendor/gpu_server_probe/config.py: the safe YAML-subset
// parser for servers_rp.yaml (parse_yaml), the strict schema (validate),
// load_config and public_server.  Values use the pyjson model: dict ->
// *pyjson.Object, list -> []any, int -> int64 (*big.Int when it does not fit),
// float -> float64, str -> string, bool, None -> nil.
package gpu

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyre"
	"arkstudio/go/internal/compat/pytext"
)

// MaxConfigBytes and MaxServers are MAX_CONFIG_BYTES and MAX_SERVERS.
const (
	MaxConfigBytes = 256 * 1024
	MaxServers     = 64
)

// ConfigError is config.ConfigError; NotFound marks the ConfigNotFound
// subclass, whose message is the path.
type ConfigError struct {
	Msg      string
	NotFound bool
}

func (e *ConfigError) Error() string { return e.Msg }

func cfgErr(format string, a ...any) error { return &ConfigError{Msg: fmt.Sprintf(format, a...)} }

// RecursionError stands in for Python's RecursionError, which the parser
// raises (instead of a ConfigError) on absurdly deep nesting.
type RecursionError struct{}

func (*RecursionError) Error() string { return "maximum recursion depth exceeded" }

// Pattern is a compiled Python regular expression used with re.match.
type Pattern struct{ re *pyre.Regexp }

func mustPattern(p string) *Pattern { return &Pattern{pyre.MustCompile(p, 0)} }

// MatchString is bool(pattern.match(s)).
func (p *Pattern) MatchString(s string) bool {
	_, ok := p.match(s)
	return ok
}

func (p *Pattern) match(s string) (pyre.Match, bool) {
	rs := []rune(s)
	budget := 1 << 30
	m, ok, err := p.re.SearchFrom(rs, 0, -1, &budget)
	if err != nil || !ok || m.Start != 0 {
		return pyre.Match{}, false
	}
	return m, true
}

var (
	topFields     = []string{"enabled", "default_scope", "defaults", "servers", "queue"}
	defaultFields = []string{"port", "user", "timeout_seconds"}
	queueFields   = []string{"enabled", "state_dir", "poll_seconds", "default_timeout_minutes",
		"max_jobs_per_gpu", "max_utilization_pct", "min_free_memory_mb",
		"max_cpu_jobs_per_host", "state_ttl_days",
		"allow_colocation", "setup", "path_map", "env"}
	pathMapFields = []string{"from", "to", "servers"}
	serverFields  = []string{"name", "host", "port", "user", "tags", "note", "enabled", "no_dispatch", "timeout_seconds",
		"backend", "gpu", "backend_config", "scope", "projects", "owner", "allowed_users", "allowed_teams"}
	validScopes   = []string{"all", "project", "projects", "owner", "users"}
	validBackends = []string{"ssh_gpu", "ssh_exec", "local_exec", "slurm", "external_script", "worker_tunnel"}
	slurmTokenRE  = mustPattern(`^[A-Za-z0-9._:,/=-]{1,128}$`)

	nameRE      = mustPattern(`^[A-Za-z0-9._-]{1,60}$`)
	hostRE      = mustPattern(`^(?=.{1,253}$)[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)
	hostV6RE    = mustPattern(`^[0-9A-Fa-f:]{2,45}$`)
	userRE      = mustPattern(`^[A-Za-z0-9._-]{1,32}$`)
	tagRE       = mustPattern(`^[A-Za-z0-9._:-]{1,40}$`)
	keyRE       = mustPattern(`^[A-Za-z_][A-Za-z0-9_-]*$`)
	inlineMapRE = mustPattern(`^([A-Za-z_][A-Za-z0-9_-]*):(?:\s+(.*))?$`)
	intTextRE   = mustPattern(`^[+-]?\d+$`)
	floatTextRE = mustPattern(`^[+-]?\d+\.\d+$`)
	envKeyRE    = mustPattern(`^(?:[A-Za-z_][A-Za-z0-9_]{0,63})\Z`) // re.fullmatch

	secretNames = map[string]bool{
		"password": true, "passphrase": true, "passwd": true, "pwd": true, "secret": true, "token": true,
		"key": true, "keyfile": true, "keydata": true, "privatekey": true, "sshkey": true,
		"apikey": true, "identity": true, "identityfile": true, "credential": true, "credentials": true,
	}
	secretSuffixes = []string{"password", "passphrase", "passwd", "secret", "token", "apikey", "privatekey"}
)

func cfgContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func cfgIsAlnumASCII(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func cfgSecretField(name string) bool {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		if cfgIsAlnumASCII(name[i]) {
			b.WriteByte(name[i])
		}
	}
	normalized := strings.ToLower(b.String())
	if secretNames[normalized] {
		return true
	}
	for _, s := range secretSuffixes {
		if strings.HasSuffix(normalized, s) {
			return true
		}
	}
	return false
}

func cfgHasControl(s string) bool {
	for _, r := range s {
		if r < 32 {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- parsing

type yline struct {
	indent int
	text   string
	number int
}

func cfgTokenize(source string) ([]yline, error) {
	var lines []yline
	for i, raw := range pytext.SplitLines(source, false) {
		number := i + 1
		if strings.Contains(raw, "\t") {
			return nil, cfgErr("line %d: tabs are not supported; indent with spaces", number)
		}
		stripped := pytext.Strip(raw)
		if stripped == "" || strings.HasPrefix(stripped, "#") {
			continue
		}
		if stripped == "---" || stripped == "..." {
			return nil, cfgErr("line %d: document markers are not supported", number)
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if indent == 0 && strings.HasPrefix(stripped, "- ") {
			return nil, cfgErr("line %d: the top level must be a mapping", number)
		}
		lines = append(lines, yline{indent, stripped, number})
	}
	if len(lines) == 0 {
		return nil, cfgErr("the server list is empty")
	}
	return lines, nil
}

func cfgUnquote(text string, number int) (string, error) {
	rs := []rune(text)
	quote := rs[0]
	body := rs[1:]
	var out []rune
	for i := 0; i < len(body); {
		c := body[i]
		if c == quote {
			if quote == '\'' && i+1 < len(body) && body[i+1] == '\'' {
				out = append(out, '\'')
				i += 2
				continue
			}
			if pytext.Strip(string(body[i+1:])) != "" {
				return "", cfgErr("line %d: unexpected text after a quoted value", number)
			}
			return string(out), nil
		}
		if quote == '"' && c == '\\' && i+1 < len(body) {
			e := body[i+1]
			switch e {
			case 'n':
				e = '\n'
			case 't':
				e = '\t'
			}
			out = append(out, e)
			i += 2
			continue
		}
		out = append(out, c)
		i++
	}
	return "", cfgErr("line %d: unterminated quoted value", number)
}

func cfgSplitInline(text string, number int) ([]string, error) {
	var parts []string
	var current strings.Builder
	var quote rune
	for _, c := range text {
		if quote != 0 {
			current.WriteRune(c)
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
			current.WriteRune(c)
		case ',':
			parts = append(parts, pytext.Strip(current.String()))
			current.Reset()
		default:
			current.WriteRune(c)
		}
	}
	if quote != 0 {
		return nil, cfgErr("line %d: unterminated quoted inline list", number)
	}
	parts = append(parts, pytext.Strip(current.String()))
	for _, p := range parts {
		if p == "" {
			return nil, cfgErr("line %d: empty item in an inline list", number)
		}
	}
	return parts, nil
}

// decimalDigits maps Unicode decimal digits (re's \d) to ASCII.
func cfgDecimalDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 {
			b.WriteRune(r)
			continue
		}
		b.WriteByte(byte('0' + cfgDigitValue(r)))
	}
	return b.String()
}

func cfgDigitValue(r rune) int {
	for _, rng := range unicode.Nd.R16 {
		if r <= 0xffff && uint16(r) >= rng.Lo && uint16(r) <= rng.Hi {
			return int(uint16(r)-rng.Lo) % 10
		}
	}
	for _, rng := range unicode.Nd.R32 {
		if uint32(r) >= rng.Lo && uint32(r) <= rng.Hi {
			return int(uint32(r)-rng.Lo) % 10
		}
	}
	return 0
}

// intValue normalizes an integer to int64 when it fits, else *big.Int.
func cfgIntValue(n *big.Int) any {
	if n.IsInt64() {
		return n.Int64()
	}
	return n
}

// parser tracks an approximation of the Python call depth so absurd nesting
// fails like CPython's recursion limit instead of succeeding.
type parser struct {
	lines []yline
	depth int
}

// callerFrames is the assumed Python stack depth (len(inspect.stack())) at
// the parse_yaml call; the real value depends on the server's call chain.
// The first failing nesting level matches CPython 3.10 for a given depth
// (checked by TestRecursionLimitAgainstCPython); the +3 is CPython overhead.
// recursionLimit is sys.getrecursionlimit().
var callerFrames = 20

const recursionLimit = 1000

func (p *parser) enter(frames int) error {
	if callerFrames+3+p.depth+frames > recursionLimit {
		return &RecursionError{}
	}
	p.depth += frames
	return nil
}

func (p *parser) scalar(text string, number int) (any, error) {
	// _scalar frame plus re.match/_compile (2) at its deepest leaf call.
	if err := p.enter(1); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	if err := p.enter(2); err != nil {
		return nil, err
	}
	p.depth -= 2
	text = pytext.Strip(text)
	if text == "" {
		return nil, nil
	}
	if text[0] == '"' || text[0] == '\'' {
		return cfgUnquote(text, number)
	}
	lowered := pytext.Lower(text)
	switch lowered {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null", "~":
		return nil, nil
	}
	if strings.HasPrefix(text, "[") && strings.HasSuffix(text, "]") {
		inner := pytext.Strip(text[1 : len(text)-1])
		if inner == "" {
			return []any{}, nil
		}
		parts, err := cfgSplitInline(inner, number)
		if err != nil {
			return nil, err
		}
		if err := p.enter(1); err != nil { // the list comprehension frame
			return nil, err
		}
		defer func() { p.depth-- }()
		out := make([]any, 0, len(parts))
		for _, part := range parts {
			v, err := p.scalar(part, number)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	if text[0] == '&' || text[0] == '*' || text[0] == '|' || text[0] == '>' || text[0] == '{' ||
		text[0] == '@' || text[0] == '`' {
		return nil, cfgErr("line %d: unsupported YAML construct %s", number, pyjson.Repr(pytext.Prefix(text, 24)))
	}
	if intTextRE.MatchString(text) {
		n, _ := new(big.Int).SetString(cfgDecimalDigits(text), 10)
		return cfgIntValue(n), nil
	}
	if floatTextRE.MatchString(text) {
		f, _ := strconv.ParseFloat(cfgDecimalDigits(text), 64)
		return f, nil
	}
	if cfgHasControl(text) {
		return nil, cfgErr("line %d: control characters are not allowed", number)
	}
	return text, nil
}

func (p *parser) block(index, indent int) (any, int, error) {
	if err := p.enter(1); err != nil {
		return nil, index, err
	}
	defer func() { p.depth-- }()
	if strings.HasPrefix(p.lines[index].text, "- ") {
		return p.list(index, indent)
	}
	return p.mapping(index, indent)
}

func cfgCredentialErr(number int, key string) error {
	return cfgErr("line %d: credential field %s is not supported; use your SSH agent or ~/.ssh/config instead",
		number, pyjson.Repr(key))
}

func (p *parser) mapping(index, indent int) (*pyjson.Object, int, error) {
	if err := p.enter(1); err != nil {
		return nil, index, err
	}
	defer func() { p.depth-- }()
	result := pyjson.NewObject()
	for index < len(p.lines) {
		line := p.lines[index]
		if line.indent < indent {
			break
		}
		if line.indent > indent {
			return nil, index, cfgErr("line %d: unexpected indentation", line.number)
		}
		if strings.HasPrefix(line.text, "- ") {
			break
		}
		key, rest, found := strings.Cut(line.text, ":")
		key = pytext.Strip(key)
		if !found || !keyRE.MatchString(key) {
			return nil, index, cfgErr("line %d: expected 'key: value'", line.number)
		}
		if err := p.enter(3); err != nil { // _secret_field -> re.sub -> _compile
			return nil, index, err
		}
		p.depth -= 3
		if cfgSecretField(key) {
			return nil, index, cfgCredentialErr(line.number, key)
		}
		if result.Has(key) {
			return nil, index, cfgErr("line %d: duplicate key %s", line.number, pyjson.Repr(key))
		}
		index++
		rest = pytext.Strip(rest)
		switch {
		case rest != "":
			v, err := p.scalar(rest, line.number)
			if err != nil {
				return nil, index, err
			}
			result.Set(key, v)
		case index < len(p.lines) && p.lines[index].indent > indent:
			v, next, err := p.block(index, p.lines[index].indent)
			if err != nil {
				return nil, next, err
			}
			result.Set(key, v)
			index = next
		default:
			result.Set(key, nil)
		}
	}
	return result, index, nil
}

func (p *parser) list(index, indent int) ([]any, int, error) {
	if err := p.enter(1); err != nil {
		return nil, index, err
	}
	defer func() { p.depth-- }()
	result := []any{}
	for index < len(p.lines) {
		line := p.lines[index]
		if line.indent < indent {
			break
		}
		if line.indent > indent {
			return nil, index, cfgErr("line %d: unexpected indentation", line.number)
		}
		if !strings.HasPrefix(line.text, "- ") {
			break
		}
		item := pytext.Strip(line.text[2:])
		index++
		if item == "" {
			if index < len(p.lines) && p.lines[index].indent > indent {
				child, next, err := p.block(index, p.lines[index].indent)
				if err != nil {
					return nil, next, err
				}
				result = append(result, child)
				index = next
			} else {
				result = append(result, nil)
			}
			continue
		}
		if m, ok := inlineMapRE.match(item); ok {
			rs := []rune(item)
			s, e, _ := m.Group(1)
			key := string(rs[s:e])
			entry := pyjson.NewObject()
			if err := p.enter(3); err != nil {
				return nil, index, err
			}
			p.depth -= 3
			if cfgSecretField(key) {
				return nil, index, cfgCredentialErr(line.number, key)
			}
			value := ""
			if s, e, ok := m.Group(2); ok {
				value = pytext.Strip(string(rs[s:e]))
			}
			if value != "" {
				v, err := p.scalar(value, line.number)
				if err != nil {
					return nil, index, err
				}
				entry.Set(key, v)
			} else {
				entry.Set(key, nil)
			}
			for index < len(p.lines) && p.lines[index].indent > indent {
				extra, next, err := p.mapping(index, p.lines[index].indent)
				if err != nil {
					return nil, next, err
				}
				if next == index {
					// CPython loops forever here (a "- " line nested under an
					// inline mapping item); report it instead of hanging.
					return nil, index, cfgErr("line %d: unexpected indentation", p.lines[index].number)
				}
				index = next
				for _, k := range extra.Keys() {
					if entry.Has(k) {
						return nil, index, cfgErr("line %d: duplicate key %s", line.number, pyjson.Repr(k))
					}
					entry.Set(k, extra.Value(k))
				}
			}
			result = append(result, entry)
			continue
		}
		v, err := p.scalar(item, line.number)
		if err != nil {
			return nil, index, err
		}
		result = append(result, v)
		if index < len(p.lines) && p.lines[index].indent > indent {
			return nil, index, cfgErr("line %d: unexpected indentation", p.lines[index].number)
		}
	}
	return result, index, nil
}

// ParseYAML is parse_yaml(source): the documented YAML subset.
func ParseYAML(source string) (*pyjson.Object, error) {
	lines, err := cfgTokenize(source)
	if err != nil {
		return nil, err
	}
	p := &parser{lines: lines, depth: 1}
	value, index, err := p.block(0, lines[0].indent)
	if err != nil {
		return nil, err
	}
	if index != len(lines) {
		return nil, cfgErr("line %d: unexpected content", lines[index].number)
	}
	obj, ok := value.(*pyjson.Object)
	if !ok {
		return nil, cfgErr("the top level must be a mapping")
	}
	return obj, nil
}
