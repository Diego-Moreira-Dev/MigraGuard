package parser

import (
	"strings"
	"unicode/utf8"

	"github.com/migraguard/migra-guard/internal/schema"
)

// Source is one SQL file of the desired schema.
type Source struct {
	// Name identifies the file in messages, for example "schema/001_general.sql".
	Name string
	// SQL is the content of the file.
	SQL string
}

// sourceFile is a Source prepared for parsing.
type sourceFile struct {
	name string
	// text is the content without a leading UTF-8 byte order mark, which
	// some editors add and which PostgreSQL's parser rejects.
	text string
}

func newSourceFile(src Source) *sourceFile {
	return &sourceFile{name: src.Name, text: strings.TrimPrefix(src.SQL, "\xEF\xBB\xBF")}
}

// position converts a byte offset in the text to a position.
func (f *sourceFile) position(offset int) schema.Position {
	offset = max(0, min(offset, len(f.text)))
	before := f.text[:offset]
	lineStart := strings.LastIndexByte(before, '\n') + 1
	return schema.Position{
		File:   f.name,
		Line:   strings.Count(before, "\n") + 1,
		Column: utf8.RuneCountInString(before[lineStart:]) + 1,
	}
}

// runeOffset returns the byte offset of the n-th character (0-based).
// PostgreSQL reports syntax error positions in characters.
func (f *sourceFile) runeOffset(n int) int {
	for i := range f.text {
		if n == 0 {
			return i
		}
		n--
	}
	return len(f.text)
}

// skipTrivia returns the offset of the first byte at or after offset that is
// not whitespace or a comment. Statement locations reported by the parser
// include the comments and whitespace that precede a statement.
func skipTrivia(text string, offset int) int {
	i := max(0, offset)
	for i < len(text) {
		switch {
		case isSpace(text[i]):
			i++
		case strings.HasPrefix(text[i:], "--"):
			end := strings.IndexByte(text[i:], '\n')
			if end < 0 {
				return len(text)
			}
			i += end + 1
		case strings.HasPrefix(text[i:], "/*"):
			i = skipBlockComment(text, i)
		default:
			return i
		}
	}
	return i
}

// skipBlockComment returns the offset just past the block comment starting at
// i. PostgreSQL block comments nest.
func skipBlockComment(text string, i int) int {
	depth := 0
	for i < len(text) {
		switch {
		case strings.HasPrefix(text[i:], "/*"):
			depth++
			i += 2
		case strings.HasPrefix(text[i:], "*/"):
			depth--
			i += 2
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return i
}

func isSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', '\v':
		return true
	}
	return false
}
