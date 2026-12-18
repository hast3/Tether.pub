package server

// Standard "VM / App info" questions. web/kb.js carries the same labels for New > VM / App info; keep the two in step.
var kbInfoQ = []string{
	"What it is",
	"Where it runs (host, IP, how to reach it)",
	"Connects to / depended on by",
	"Human/admin login for this VM (user name, how to get in)",
	"Credentials entry where that sign-in is kept (never the value)",
	"Default or first account changed or secured? (yes / no / unknown)",
	"Backup coverage",
	"Owner",
	"Tether agent installed? (Y/N) If yes, it runs as `tether`",
	"Last reviewed",
}
