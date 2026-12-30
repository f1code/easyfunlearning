// Package reminder holds the files the kid's computer needs.
package reminder

import "embed"

//go:embed install.py reminder.py logic.py README.txt
var Files embed.FS
