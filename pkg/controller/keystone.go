package controller

import "regexp"

var keystoneRe = regexp.MustCompile(`(?i)\bkey[\s-]?stone\b`)

// NameCommand turns Command's name in Germany and Kola, "Keystone", into
// "command", so "pushing Keystone" is taken like "pushing Command".
func NameCommand(text string) string { return keystoneRe.ReplaceAllString(text, "command") }
