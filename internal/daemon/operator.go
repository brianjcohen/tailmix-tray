package daemon

import (
	"errors"
	"os/user"
	"slices"
	"strconv"
	"strings"
)

// Account is who is asking: a user's name, numeric ID and group IDs,
// including the primary group.
type Account struct {
	Name string
	UID  uint32
	GIDs []uint32
}

// Resolver looks up the IDs of user and group names, as tailmixd does when
// it reads its operator list. A name that does not exist must be reported
// as user.UnknownUserError or user.UnknownGroupError; any other error is
// taken as a failure that may pass.
type Resolver struct {
	UserID  func(name string) (string, error)
	GroupID func(name string) (string, error)
}

// SystemResolver resolves names through the system's user database.
var SystemResolver = Resolver{
	UserID: func(name string) (string, error) {
		u, err := user.Lookup(name)
		if err != nil {
			return "", err
		}
		return u.Uid, nil
	},
	GroupID: func(name string) (string, error) {
		g, err := user.LookupGroup(name)
		if err != nil {
			return "", err
		}
		return g.Gid, nil
	},
}

// CheckOperator reports whether tailmixd's operator list admits account,
// and whether that answer is sure: it is not when a lookup failed for a
// reason that may pass, such as a directory server timing out, unless an
// entry admitted the account anyway.
func CheckOperator(operators []string, account Account, resolve Resolver) (is, sure bool) {
	sure = true
	check := func(lookup func(string) (string, error)) func(string) (string, error) {
		return func(name string) (string, error) {
			id, err := lookup(name)
			var noUser user.UnknownUserError
			var noGroup user.UnknownGroupError
			if err != nil && !errors.As(err, &noUser) && !errors.As(err, &noGroup) {
				sure = false
			}
			return id, err
		}
	}
	is = IsOperator(operators, account, Resolver{UserID: check(resolve.UserID), GroupID: check(resolve.GroupID)})
	return is, sure || is
}

// IsOperator reports whether tailmixd's operator list admits account. It
// reads each entry exactly as tailmixd does: "NAME" or "user:NAME" names a
// user and "uid:N" a user ID; "group:NAME" names a group and "gid:N" a
// group ID; nothing is trimmed, and entries tailmixd cannot resolve are
// skipped, as tailmixd skips them. Names are compared by the IDs they
// resolve to. Root is always admitted.
//
// On macOS tailmixd takes groups from the connecting process rather than the
// user database, so the two can disagree until the user logs in again after
// a group change.
func IsOperator(operators []string, account Account, resolve Resolver) bool {
	if account.UID == 0 {
		return true
	}
	for _, entry := range operators {
		kind, value, found := strings.Cut(entry, ":")
		if !found {
			kind, value = "user", entry
		}
		if value == "" {
			continue
		}
		var id string
		var err error
		switch kind {
		case "user":
			id, err = resolve.UserID(value)
		case "uid":
			id = value
		case "group":
			id, err = resolve.GroupID(value)
		case "gid":
			id = value
		default:
			continue
		}
		if err != nil {
			continue
		}
		n, err := strconv.ParseUint(id, 10, 32)
		if err != nil {
			continue
		}
		switch kind {
		case "user", "uid":
			if uint32(n) == account.UID {
				return true
			}
		default:
			if slices.Contains(account.GIDs, uint32(n)) {
				return true
			}
		}
	}
	return false
}
