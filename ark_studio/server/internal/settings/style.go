// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
)

// Go-only (T-0723, D-0562, D-0563=A, D-0566=A): personal UI style preferences
// stored under profile prefs.appearance.style.  Omitted from JSON when all
// fields are empty or at defaults, preserving byte-identical contract parity
// with Python for accounts that have not configured a custom style.

const (
	MaxCustomCSSBytes         = 32 * 1024
	MaxSavedStyles            = 20
	maxFontStackLen           = 240
	maxSavedStyleNameLen      = 64
	maxSavedStyleUpdatedAtLen = 40
)

var (
	stylePresets       = []string{"ark-classic", "linear-precision", "soft-glass", "editorial-paper", "terminal-mono", "nordic-minimal"}
	styleDarkSoftModes = []string{"inherit", "off", "on"}
	styleFontPresets   = []string{"system", "geometric", "editorial", "mono"}
	styleRadiusScales  = []string{"sharp", "small", "medium", "large", "pill"}
	styleShadowStyles  = []string{"none", "subtle", "elevated", "ambient", "hard"}
	styleDensities     = []string{"compact", "default", "comfortable"}
	styleCardModes     = []string{"solid", "elevated", "tinted", "frosted", "bordered", "flat"}

	safeFontStackRe = regexp.MustCompile(`^[A-Za-z0-9 ,"'_\-\.]+$`)
	savedStyleIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}\z`)
	cssURLRe        = regexp.MustCompile(`(?i)\burl\s*\(([^)]*)\)`)
	cssEscapeRe     = regexp.MustCompile(`\\([0-9a-fA-F]{1,6})\s?|\\([^\r\n\f])`)
)

// ValidateCustomCSS validates personal Custom CSS against D-0563=A rules:
// <= 32KB UTF-8, no control chars (except tab/LF/CR), balanced comments/strings/
// braces, blocked dangerous at-rules/expressions/tags, and restricted url().
func ValidateCustomCSS(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", &Error{"custom_css must be valid UTF-8"}
	}
	if len(raw) > MaxCustomCSSBytes {
		return "", &Error{fmt.Sprintf("custom_css exceeds %d byte limit", MaxCustomCSSBytes)}
	}
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	for _, r := range raw {
		if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0x7f {
			return "", &Error{"custom_css contains forbidden control characters"}
		}
	}
	stripped, err := scanAndStripCSS(raw)
	if err != nil {
		return "", err
	}
	decoded := decodeCSSEscapes(stripped)
	lower := strings.ToLower(decoded)
	rawLower := strings.ToLower(raw)
	for _, needle := range []string{"</style", "<!--"} {
		if strings.Contains(rawLower, needle) || strings.Contains(lower, needle) {
			return "", &Error{"custom_css contains forbidden sequence: " + needle}
		}
	}
	blocked := []struct {
		needle string
		label  string
	}{
		{"@import", "@import"},
		{"@charset", "@charset"},
		{"expression(", "expression("},
		{"-moz-binding", "-moz-binding"},
		{"behavior:", "behavior:"},
		{"javascript:", "javascript:"},
		{"vbscript:", "vbscript:"},
	}
	for _, rule := range blocked {
		if strings.Contains(lower, rule.needle) {
			return "", &Error{"custom_css disallows " + rule.label}
		}
	}
	// Check url(...) arguments (only data:image/ and safe relative ./ allowed).
	for _, match := range cssURLRe.FindAllStringSubmatch(decoded, -1) {
		arg := strings.TrimSpace(match[1])
		arg = strings.Trim(arg, `"'`)
		arg = strings.TrimSpace(arg)
		if err := validateCSSURL(arg); err != nil {
			return "", err
		}
	}
	return raw, nil
}

func validateCSSURL(arg string) error {
	if arg == "" {
		return &Error{"custom_css contains empty url()"}
	}
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, arg)
	if strings.HasPrefix(clean, "http://") || strings.HasPrefix(clean, "https://") || strings.HasPrefix(clean, "//") {
		return &Error{"custom_css disallows external url(): " + arg}
	}
	if strings.HasPrefix(clean, "javascript:") || strings.HasPrefix(clean, "vbscript:") || strings.HasPrefix(clean, "file:") {
		return &Error{"custom_css disallows unsafe url() scheme"}
	}
	if strings.HasPrefix(clean, "data:") {
		if strings.HasPrefix(clean, "data:image/") {
			return nil
		}
		return &Error{"custom_css data: url() must be data:image/"}
	}
	if strings.HasPrefix(clean, "./") {
		if strings.Contains(clean, "..") {
			return &Error{"custom_css relative url() cannot traverse parent directories"}
		}
		return nil
	}
	return &Error{"custom_css url() must use data:image/ or relative ./ path"}
}

func decodeCSSEscapes(s string) string {
	return cssEscapeRe.ReplaceAllStringFunc(s, func(tok string) string {
		if len(tok) < 2 {
			return tok
		}
		body := tok[1:]
		if len(body) == 1 && !isHexDigit(body[0]) {
			return body
		}
		hexPart := strings.TrimSpace(body)
		n, err := strconv.ParseInt(hexPart, 16, 32)
		if err != nil || n <= 0 || n > unicode.MaxRune {
			return ""
		}
		return string(rune(n))
	})
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// scanAndStripCSS validates balanced comments, strings and braces, returning
// the CSS with comment bodies replaced by spaces so token smuggling like
// `@im/**/port` is caught reliably.
func scanAndStripCSS(raw string) (string, error) {
	var b strings.Builder
	b.Grow(len(raw))
	depth := 0
	var quote byte
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if quote != 0 {
			b.WriteByte(ch)
			if ch == '\\' && i+1 < len(raw) {
				i++
				b.WriteByte(raw[i])
				continue
			}
			if ch == '\n' || ch == '\r' {
				return "", &Error{"custom_css has an unclosed string literal"}
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '/' && i+1 < len(raw) && raw[i+1] == '*' {
			end := strings.Index(raw[i+2:], "*/")
			if end < 0 {
				return "", &Error{"custom_css has an unclosed /* comment"}
			}
			i = i + 2 + end + 1
			continue
		}
		if ch == '*' && i+1 < len(raw) && raw[i+1] == '/' {
			return "", &Error{"custom_css has an unexpected */ comment terminator"}
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			b.WriteByte(ch)
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth < 0 {
				return "", &Error{"custom_css has unmatched closing brace }"}
			}
		}
		b.WriteByte(ch)
	}
	if quote != 0 {
		return "", &Error{"custom_css has an unclosed string literal"}
	}
	if depth != 0 {
		return "", &Error{"custom_css has unclosed brace {"}
	}
	return b.String(), nil
}

func cleanFontStack(key string, v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", &Error{"style.tokens." + key + " must be a string"}
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if len(s) > maxFontStackLen || !safeFontStackRe.MatchString(s) {
		return "", &Error{"style.tokens." + key + " contains invalid characters"}
	}
	lower := strings.ToLower(s)
	if strings.Contains(lower, "url(") || strings.Contains(lower, "expression(") {
		return "", &Error{"style.tokens." + key + " contains disallowed sequence"}
	}
	return s, nil
}

func cleanStyleNumber(name string, v any, min, max float64) (float64, error) {
	n, ok := gdNumberValue(v)
	if !ok {
		return 0, &Error{name + " must be a number"}
	}
	if n < min || n > max {
		return 0, &Error{name + " must be between " + fmtG(min) + " and " + fmtG(max)}
	}
	return math.Round(n*1000) / 1000, nil
}

func cleanStyleTokens(value any, strict bool) (*pyjson.Object, error) {
	out := pyjson.NewObject()
	if value == nil {
		return out, nil
	}
	src, ok := value.(*pyjson.Object)
	if !ok {
		if strict {
			return nil, &Error{"style.tokens must be an object"}
		}
		return out, nil
	}
	allowed := map[string]bool{
		"font_preset": true, "font_sans": true, "font_display": true, "font_mono": true,
		"type_scale": true, "radius_scale": true, "border_width": true, "shadow_style": true,
		"density": true, "motion_scale": true, "surface_blur": true, "card_bg_mode": true,
	}
	if strict {
		var unknown []string
		for _, k := range src.Keys() {
			if !allowed[k] {
				unknown = append(unknown, k)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return nil, &Error{"unknown style token: " + strings.Join(unknown, ", ")}
		}
	}
	order := []string{
		"font_preset", "font_sans", "font_display", "font_mono",
		"type_scale", "radius_scale", "border_width", "shadow_style",
		"density", "motion_scale", "surface_blur", "card_bg_mode",
	}
	for _, k := range order {
		raw, has := src.Get(k)
		if !has || raw == nil {
			continue
		}
		var clean any
		var err error
		switch k {
		case "font_preset":
			if s, ok := raw.(string); ok && contains(styleFontPresets, s) {
				clean = s
			} else {
				err = &Error{"style.tokens.font_preset must be one of " + strings.Join(styleFontPresets, ", ")}
			}
		case "font_sans", "font_display", "font_mono":
			var s string
			s, err = cleanFontStack(k, raw)
			if err == nil && s != "" {
				clean = s
			}
		case "type_scale":
			clean, err = cleanStyleNumber("style.tokens.type_scale", raw, 0.92, 1.12)
		case "radius_scale":
			if s, ok := raw.(string); ok && contains(styleRadiusScales, s) {
				clean = s
			} else {
				err = &Error{"style.tokens.radius_scale must be one of " + strings.Join(styleRadiusScales, ", ")}
			}
		case "border_width":
			clean, err = cleanStyleNumber("style.tokens.border_width", raw, 0.5, 2.5)
		case "shadow_style":
			if s, ok := raw.(string); ok && contains(styleShadowStyles, s) {
				clean = s
			} else {
				err = &Error{"style.tokens.shadow_style must be one of " + strings.Join(styleShadowStyles, ", ")}
			}
		case "density":
			if s, ok := raw.(string); ok && contains(styleDensities, s) {
				clean = s
			} else {
				err = &Error{"style.tokens.density must be one of " + strings.Join(styleDensities, ", ")}
			}
		case "motion_scale":
			clean, err = cleanStyleNumber("style.tokens.motion_scale", raw, 0, 1.5)
		case "surface_blur":
			clean, err = cleanStyleNumber("style.tokens.surface_blur", raw, 0, 20)
		case "card_bg_mode":
			if s, ok := raw.(string); ok && contains(styleCardModes, s) {
				clean = s
			} else {
				err = &Error{"style.tokens.card_bg_mode must be one of " + strings.Join(styleCardModes, ", ")}
			}
		}
		if err != nil {
			if strict {
				return nil, err
			}
			continue
		}
		if clean != nil {
			out.Set(k, clean)
		}
	}
	return out, nil
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func cleanSavedStyle(value any, strict bool) (*pyjson.Object, error) {
	src, ok := value.(*pyjson.Object)
	if !ok {
		return nil, &Error{"style.saved_styles entries must be objects"}
	}
	if strict {
		allowed := map[string]bool{
			"id": true, "name": true, "base_preset": true, "dark_soft_mode": true,
			"tokens": true, "palette": true, "custom_css": true, "updated_at": true,
		}
		var unknown []string
		for _, k := range src.Keys() {
			if !allowed[k] {
				unknown = append(unknown, k)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return nil, &Error{"unknown saved style field: " + strings.Join(unknown, ", ")}
		}
	}
	idRaw, _ := src.Value("id").(string)
	id := strings.TrimSpace(idRaw)
	if !savedStyleIDRe.MatchString(id) {
		return nil, &Error{"saved style id must be 1-64 ASCII letters, digits, _ or -"}
	}
	nameRaw, _ := src.Value("name").(string)
	name := strings.TrimSpace(nameRaw)
	nameLen := utf8.RuneCountInString(name)
	if nameLen < 1 || nameLen > maxSavedStyleNameLen || hasControlChar(name) {
		return nil, &Error{"saved style name must be 1-64 printable characters"}
	}
	basePreset := "ark-classic"
	if raw, has := src.Get("base_preset"); has && raw != nil {
		s, ok := raw.(string)
		s = strings.TrimSpace(strings.ToLower(s))
		if ok && contains(stylePresets, s) {
			basePreset = s
		} else if strict {
			return nil, &Error{"saved style base_preset must be one of " + strings.Join(stylePresets, ", ")}
		}
	}
	darkSoftMode := "inherit"
	if raw, has := src.Get("dark_soft_mode"); has && raw != nil {
		s, ok := raw.(string)
		s = strings.TrimSpace(strings.ToLower(s))
		if ok && contains(styleDarkSoftModes, s) {
			darkSoftMode = s
		} else if strict {
			return nil, &Error{"saved style dark_soft_mode must be one of " + strings.Join(styleDarkSoftModes, ", ")}
		}
	}
	tokens, err := cleanStyleTokens(src.Value("tokens"), strict)
	if err != nil {
		return nil, err
	}
	var pal *pyjson.Object
	if raw, has := src.Get("palette"); has && raw != nil {
		p, pErr := personalPalette(raw)
		if pErr != nil {
			if strict {
				return nil, pErr
			}
		} else {
			pal = p
		}
	}
	customCSS := ""
	if raw, has := src.Get("custom_css"); has && raw != nil {
		s, ok := raw.(string)
		if !ok {
			if strict {
				return nil, &Error{"saved style custom_css must be a string"}
			}
		} else {
			clean, cssErr := ValidateCustomCSS(s)
			if cssErr != nil {
				if strict {
					return nil, cssErr
				}
			} else {
				customCSS = clean
			}
		}
	}
	updatedAt := ""
	if raw, has := src.Get("updated_at"); has && raw != nil {
		s, ok := raw.(string)
		s = strings.TrimSpace(s)
		if ok && len(s) <= maxSavedStyleUpdatedAtLen && !hasControlChar(s) {
			updatedAt = s
		} else if strict {
			return nil, &Error{"saved style updated_at is invalid"}
		}
	}
	out := pyjson.NewObject("id", id, "name", name, "base_preset", basePreset)
	if darkSoftMode != "inherit" {
		out.Set("dark_soft_mode", darkSoftMode)
	}
	if tokens.Len() > 0 {
		out.Set("tokens", tokens)
	}
	if pal != nil {
		out.Set("palette", pal)
	}
	if customCSS != "" {
		out.Set("custom_css", customCSS)
	}
	if updatedAt != "" {
		out.Set("updated_at", updatedAt)
	}
	return out, nil
}

func cleanSavedStyles(value any, strict bool) ([]any, map[string]bool, error) {
	if value == nil {
		return nil, nil, nil
	}
	list, ok := value.([]any)
	if !ok {
		if strict {
			return nil, nil, &Error{"style.saved_styles must be an array"}
		}
		return nil, nil, nil
	}
	if strict && len(list) > MaxSavedStyles {
		return nil, nil, &Error{fmt.Sprintf("style.saved_styles cannot exceed %d items", MaxSavedStyles)}
	}
	out := make([]any, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, raw := range list {
		if len(out) >= MaxSavedStyles {
			break
		}
		entry, err := cleanSavedStyle(raw, strict)
		if err != nil {
			if strict {
				return nil, nil, err
			}
			continue
		}
		id, _ := entry.Value("id").(string)
		if seen[id] {
			if strict {
				return nil, nil, &Error{"duplicate saved style id: " + id}
			}
			continue
		}
		seen[id] = true
		out = append(out, entry)
	}
	return out, seen, nil
}

// NormalizeStyle validates and normalizes a personal style object.
// When strict is false (read path), malformed fields are dropped leniently.
// Returns an empty object when everything is at defaults (so callers omit
// the optional "style" key from JSON).
func NormalizeStyle(value any, strict bool) (*pyjson.Object, error) {
	out := pyjson.NewObject()
	if value == nil {
		return out, nil
	}
	src, ok := value.(*pyjson.Object)
	if !ok {
		if strict {
			return nil, &Error{"style must be an object"}
		}
		return out, nil
	}
	if strict {
		var unknown []string
		for _, k := range src.Keys() {
			if k != "preset" && k != "dark_soft_mode" && k != "tokens" && k != "custom_css" && k != "active_custom_id" && k != "saved_styles" {
				unknown = append(unknown, k)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return nil, &Error{"unknown style field: " + strings.Join(unknown, ", ")}
		}
	}
	preset := "ark-classic"
	if raw, has := src.Get("preset"); has && raw != nil {
		s, ok := raw.(string)
		s = strings.TrimSpace(strings.ToLower(s))
		if ok && contains(stylePresets, s) {
			preset = s
		} else if strict {
			return nil, &Error{"style.preset must be one of " + strings.Join(stylePresets, ", ")}
		}
	}
	darkSoftMode := "inherit"
	if raw, has := src.Get("dark_soft_mode"); has && raw != nil {
		s, ok := raw.(string)
		s = strings.TrimSpace(strings.ToLower(s))
		if ok && contains(styleDarkSoftModes, s) {
			darkSoftMode = s
		} else if strict {
			return nil, &Error{"style.dark_soft_mode must be one of " + strings.Join(styleDarkSoftModes, ", ")}
		}
	}
	tokens, err := cleanStyleTokens(src.Value("tokens"), strict)
	if err != nil {
		return nil, err
	}
	customCSS := ""
	if raw, has := src.Get("custom_css"); has && raw != nil {
		s, ok := raw.(string)
		if !ok {
			if strict {
				return nil, &Error{"style.custom_css must be a string"}
			}
		} else {
			clean, cssErr := ValidateCustomCSS(s)
			if cssErr != nil {
				if strict {
					return nil, cssErr
				}
			} else {
				customCSS = clean
			}
		}
	}
	savedStyles, savedIDs, err := cleanSavedStyles(src.Value("saved_styles"), strict)
	if err != nil {
		return nil, err
	}
	activeCustomID := ""
	if raw, has := src.Get("active_custom_id"); has && raw != nil {
		s, ok := raw.(string)
		if !ok {
			if strict {
				return nil, &Error{"style.active_custom_id must be a string"}
			}
		} else {
			s = strings.TrimSpace(s)
			if s != "" {
				if !savedStyleIDRe.MatchString(s) {
					if strict {
						return nil, &Error{"style.active_custom_id is invalid"}
					}
				} else if savedIDs[s] {
					activeCustomID = s
				} else if strict {
					return nil, &Error{"style.active_custom_id must match a saved style"}
				}
			}
		}
	}
	if preset == "ark-classic" && darkSoftMode == "inherit" && tokens.Len() == 0 && customCSS == "" && len(savedStyles) == 0 {
		return out, nil
	}
	out.Set("preset", preset)
	if darkSoftMode != "inherit" {
		out.Set("dark_soft_mode", darkSoftMode)
	}
	if tokens.Len() > 0 {
		out.Set("tokens", tokens)
	}
	if customCSS != "" {
		out.Set("custom_css", customCSS)
	}
	if activeCustomID != "" {
		out.Set("active_custom_id", activeCustomID)
	}
	if len(savedStyles) > 0 {
		out.Set("saved_styles", savedStyles)
	}
	return out, nil
}
