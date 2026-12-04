package daemon

import (
	"slices"
	"strconv"
	"strings"
)

// Account is who is asking: a user's name, ID and group IDs, and the names
// of those groups.
type Account struct {
	Name       string
	UID        string
	GroupIDs   []string
	GroupNames []string
}

// sameID compares two numeric IDs as numbers, as tailmixd parses them, so
// that "01000" matches "1000".
func sameID(a, b string) bool {
	x, err := strconv.ParseUint(strings.TrimSpace(a), 10, 32)
	if err != nil {
		return false
	}
	y, err := strconv.ParseUint(strings.TrimSpace(b), 10, 32)
	return err == nil && x == y
}

// IsOperator reports whether tailmixd's operator list includes account,
// matching entries the way tailmixd does: a bare user name, "uid:N",
// "gid:N" or "group:NAME", the last two by group membership. Root is always
// allowed.
//
// It judges groups from the user database. tailmixd on macOS uses the
// connecting process's groups instead, which differ until the user logs in
// again after a group change; then the two can briefly disagree.
func IsOperator(operators []string, account Account) bool {
	if account.UID == "0" {
		return true
	}
	for _, entry := range operators {
		kind, value, found := strings.Cut(strings.TrimSpace(entry), ":")
		if !found {
			kind, value = "user", kind
		}
		switch kind {
		case "user":
			if value == account.Name {
				return true
			}
		case "uid":
			if sameID(value, account.UID) {
				return true
			}
		case "gid":
			if slices.ContainsFunc(account.GroupIDs, func(gid string) bool { return sameID(value, gid) }) {
				return true
			}
		case "group":
			if slices.Contains(account.GroupNames, value) {
				return true
			}
		}
	}
	return false
}
