package picker

// Naming accounts (setup.md 8.5, Flags): --account places on one account only, --exclude
// leaves accounts out of the pick.

// NotNamedText and LeftOutText are why --account and --exclude leave an account out.
const (
	NotNamedText = "not the account asked for (--account)"
	LeftOutText  = "left out (--exclude)"
)

// leftOut is why the caller's naming leaves key out ("": it does not).
func leftOut(only string, exclude map[string]bool, key string) string {
	switch {
	case exclude[key]:
		return LeftOutText
	case only != "" && only != key:
		return NotNamedText
	}
	return ""
}
