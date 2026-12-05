//go:build (linux || freebsd || openbsd || netbsd) && !android

package desktop

import (
	"os"
	"strconv"
	"strings"
)

// kconfigValue reads one key from a cascade of KDE config files the way
// KConfig does. paths are listed highest priority first, as XDG directories
// are. Files are read from the lowest priority up, so a later-read file
// overrides an earlier one, except where a file marks the whole file, the
// group or the key immutable with [$i]. Within one file the last entry
// wins. Localized keys (key[de]=) are ignored, [$e] expands environment
// variables, and [$d] deletes the key.
func kconfigValue(paths []string, group, key string) (string, bool) {
	var (
		value  string
		found  bool
		locked bool
	)
	for i := len(paths) - 1; i >= 0 && !locked; i-- {
		data, err := os.ReadFile(paths[i])
		if err != nil {
			continue
		}
		fileLocked, groupLocked, in, top := false, false, false, true
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || line[0] == '#' {
				continue
			}
			if line[0] == '[' {
				if top && line == "[$i]" {
					fileLocked = true
					continue
				}
				top = false
				name, imm := strings.CutSuffix(line, "[$i]")
				in = name == "["+group+"]"
				if in && imm {
					groupLocked = true
				}
				continue
			}
			top = false
			if !in {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			name, flags, ok := kconfigKey(strings.TrimSpace(k))
			if !ok || name != key {
				continue
			}
			switch {
			case strings.Contains(flags, "d"):
				value, found = "", false
			case strings.Contains(flags, "e"):
				value, found = os.ExpandEnv(kconfigUnescape(strings.TrimSpace(v))), true
			default:
				value, found = kconfigUnescape(strings.TrimSpace(v)), true
			}
			if strings.Contains(flags, "i") {
				locked = true
			}
		}
		if fileLocked || groupLocked {
			locked = true
		}
	}
	return value, found
}

// kconfigKey splits a key such as name[$ie] into its name and flags. It
// reports false for a localized key, such as name[de] or name[de][$i].
func kconfigKey(k string) (name, flags string, ok bool) {
	name, rest, _ := strings.Cut(k, "[")
	name = strings.TrimSpace(name)
	if rest == "" {
		return name, "", true
	}
	for _, part := range strings.Split("["+rest, "]") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = strings.TrimPrefix(part, "[")
		if !strings.HasPrefix(part, "$") {
			return "", "", false // a locale
		}
		flags += part[1:]
	}
	return name, flags, true
}

// kconfigUnescape undoes KConfig's escapes in a value.
func kconfigUnescape(v string) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '\\' || i+1 == len(v) {
			b.WriteByte(v[i])
			continue
		}
		i++
		switch v[i] {
		case 's':
			b.WriteByte(' ')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		default:
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

// parseKColor reads a color as KConfig writes it: "r,g,b" or "r,g,b,a", or
// "#rgb", "#rrggbb" or "#aarrggbb".
func parseKColor(v string) (r, g, b int, ok bool) {
	v = strings.TrimSpace(v)
	if hex, isHex := strings.CutPrefix(v, "#"); isHex {
		n, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return 0, 0, 0, false
		}
		switch len(hex) {
		case 3:
			r, g, b = int(n>>8&0xf)*17, int(n>>4&0xf)*17, int(n&0xf)*17
		case 6, 8: // #aarrggbb keeps the color in the low 24 bits
			r, g, b = int(n>>16&0xff), int(n>>8&0xff), int(n&0xff)
		default:
			return 0, 0, 0, false
		}
		return r, g, b, true
	}
	parts := strings.Split(v, ",")
	if len(parts) != 3 && len(parts) != 4 {
		return 0, 0, 0, false
	}
	var c [3]int
	for i := range c {
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err != nil || n < 0 || n > 255 {
			return 0, 0, 0, false
		}
		c[i] = n
	}
	return c[0], c[1], c[2], true
}
