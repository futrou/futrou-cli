package utils

import (
	"fmt"
	"strings"
)

// SplitCommand splits a command line into arguments by the rules Nasua applies to a typed entrypoint: words are
// separated by whitespace, single quotes keep everything literal, double quotes keep spaces, a backslash escapes
// the next character outside single quotes, and nothing is expanded.
func SplitCommand(line string) ([]string, error) {
	var words []string
	var current strings.Builder
	inWord, escaped := false, false
	var quote rune
	for _, r := range line {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, inWord = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inWord {
				words = append(words, current.String())
				current.Reset()
				inWord = false
			}
		default:
			current.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in command")
	}
	if escaped {
		return nil, fmt.Errorf("trailing backslash in command")
	}
	if inWord {
		words = append(words, current.String())
	}
	return words, nil
}

// JoinCommand is the command line of arguments: a word that SplitCommand would take apart (it holds whitespace, a
// quote or a backslash, or is empty) is put in double quotes, so SplitCommand gives back exactly the arguments.
func JoinCommand(parts []string) string {
	quoted := make([]string, len(parts))
	for i, part := range parts {
		quoted[i] = QuoteWord(part)
	}
	return strings.Join(quoted, " ")
}

// QuoteWord writes one argument as a word of a command line.
func QuoteWord(word string) string {
	if word != "" && !strings.ContainsAny(word, " \t\n'\"\\") {
		return word
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(word) + `"`
}
