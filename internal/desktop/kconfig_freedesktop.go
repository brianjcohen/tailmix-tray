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
// wins, unless an earlier one was immutable. Localized keys (key[de]=) are
// ignored, [$e] expands environment variables ($$ is a literal $), and
// [$d] deletes the key.
func kconfigValue(paths []string, group, key string) (string, bool) {
	var (
		value  string
		found  bool
		locked bool
	)
	for i := len(paths) - 1; i >= 0 && !locked; i-- {
		data, ok := readRegular(paths[i])
		if !ok {
			continue
		}
		// fileLocked: a [$i] line, anywhere, locks the whole file.
		// groupImm: the current header of the group is locked.
		// groupLocked: some header of the group in this file was.
		var fileLocked, groupImm, groupLocked, keyLocked, in bool
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || line[0] == '#' {
				continue
			}
			if line[0] == '[' {
				if line == "[$i]" {
					fileLocked, in = true, false
					continue
				}
				name, imm := strings.CutSuffix(line, "[$i]")
				in = name == "["+group+"]"
				groupImm = in && imm
				if groupImm {
					groupLocked = true
				}
				continue
			}
			if !in || keyLocked {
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
				value, found = kconfigExpand(kconfigUnescape(strings.TrimSpace(v))), true
			default:
				value, found = kconfigUnescape(strings.TrimSpace(v)), true
			}
			// An immutable entry also holds against later ones in this
			// file.
			if strings.Contains(flags, "i") || groupImm || fileLocked {
				keyLocked = true
			}
		}
		if fileLocked || groupLocked || keyLocked {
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

// kconfigExpand expands $VAR and ${VAR}, with $$ for a literal $.
// Anything else after a $ is left as written, including $(command), which
// KConfig would run.
func kconfigExpand(v string) string {
	isName := func(c byte) bool {
		return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '$' || i+1 == len(v) {
			b.WriteByte(v[i])
			continue
		}
		switch c := v[i+1]; {
		case c == '$':
			b.WriteByte('$')
			i++
		case c == '{':
			end := strings.IndexByte(v[i+2:], '}')
			if end <= 0 {
				b.WriteByte('$')
				continue
			}
			b.WriteString(os.Getenv(v[i+2 : i+2+end]))
			i += 2 + end
		case isName(c):
			j := i + 1
			for j < len(v) && isName(v[j]) {
				j++
			}
			b.WriteString(os.Getenv(v[i+1 : j]))
			i = j - 1
		default:
			b.WriteByte('$')
		}
	}
	return b.String()
}

// readRegular reads a config file, skipping anything that is not a regular
// file, such as a FIFO that would block, and anything implausibly large.
func readRegular(path string) ([]byte, bool) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, false
	}
	data, err := os.ReadFile(path)
	return data, err == nil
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
		case 'x':
			if n, err := strconv.ParseUint(v[i+1:min(i+3, len(v))], 16, 8); err == nil && i+3 <= len(v) {
				b.WriteByte(byte(n))
				i += 2
				continue
			}
			b.WriteByte('x')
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
	var c [4]int
	for i, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 || n > 255 {
			return 0, 0, 0, false
		}
		c[i] = n
	}
	return c[0], c[1], c[2], true
}
