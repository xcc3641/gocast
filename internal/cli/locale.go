package cli

import (
	"os"

	"github.com/egoist/mygo/i18n"
)

// Locale is the language Gocast shows, worked out as MyGo does, without
// starting its UI: MYGO_LOCALE, else the language System Settings has for
// the app with the identifier id, else the user's languages, the first
// that Gocast is written in.
func Locale(id string) string {
	return localeOf(os.Getenv("MYGO_LOCALE"), appleLanguages(id), appleLanguages(""), i18n.Languages())
}

func localeOf(env string, own, user, supported []string) string {
	var want []string
	if tag := i18n.Normalize(env); tag != "" {
		want = append(want, tag)
	} else if len(own) > 0 {
		want = append(want, own[0])
	}
	if m := i18n.Match(append(want, user...), supported); m != "" {
		return m
	}
	return supported[0]
}
