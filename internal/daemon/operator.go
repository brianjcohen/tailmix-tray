package daemon

import (
	"slices"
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

// IsOperator reports whether tailmixd's operator list includes account,
// matching entries the way tailmixd does: a bare user name, "uid:N",
// "gid:N" or "group:NAME", the last two by group membership. Root is always
// allowed.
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
			if value == account.UID {
				return true
			}
		case "gid":
			if slices.Contains(account.GroupIDs, value) {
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
