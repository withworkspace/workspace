package runs

import (
	"slices"
	"strings"
)

// A task's recipe is run with args (ws run test -- -run TestFoo): they're
// put after its command, each quoted for the shell it runs in, as just and
// npm run do. The run keeps them (Record.Args), so it's said, joined and
// asked for again with them.

// WithArgs is command with args after it, each quoted for /bin/sh.
func WithArgs(command string, args []string) string {
	if len(args) == 0 {
		return command
	}
	return command + " " + ArgsSaid(args)
}

// ArgsSaid is args as a shell reads them back: each word quoted where it
// has to be, between spaces.
func ArgsSaid(args []string) string {
	words := make([]string, len(args))
	for i, a := range args {
		words[i] = Quote(a)
	}
	return strings.Join(words, " ")
}

// Quote is s as one word for /bin/sh: as it is where every character is
// plain, else in single quotes, each ' in it closed, escaped and opened
// again.
func Quote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !plainArg(r) }) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// plainArg is whether r needs no quoting in a word of the shell's. Braces
// are quoted: bash, as macOS's /bin/sh, expands {a,b}.
func plainArg(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@%+,", r)
}

// SameArgs is whether a run given a was asked for with b: none and none,
// or the same words in the same order.
func SameArgs(a, b []string) bool { return slices.Equal(a, b) }
