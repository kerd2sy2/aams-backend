package database

import "strings"

// EscapeLike escapes SQL LIKE/ILIKE wildcard characters (\, %, _) in user search input.
func EscapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
