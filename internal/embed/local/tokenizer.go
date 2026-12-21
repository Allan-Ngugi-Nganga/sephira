package local

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const maxInputCharsPerWord = 100

// tokenize runs the BERT WordPiece pipeline the model was trained with:
// clean + lower + strip accents (BertNormalizer), split on whitespace and
// punctuation with CJK characters isolated (BertPreTokenizer), then greedy
// longest-match WordPiece. Special tokens are not added — the model averages
// only real token vectors.
func (l *Local) tokenize(text string) []int32 {
	normalized := normalize(text)
	var ids []int32
	start := 0
	flush := func(end int) {
		if end > start {
			ids = l.wordpiece(normalized[start:end], ids)
		}
	}
	for i := 0; i < len(normalized); {
		r, size := utf8.DecodeRuneInString(normalized[i:])
		switch {
		case r == ' ':
			flush(i)
			i += size
			start = i
		case isPunc(r):
			flush(i)
			ids = l.wordpiece(string(r), ids)
			i += size
			start = i
		default:
			i += size
		}
	}
	flush(len(normalized))
	return ids
}

// normalize mirrors BertNormalizer(clean_text, handle_chinese_chars,
// strip_accents, lowercase).
func normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch {
		case r == 0 || r == '\uFFFD' || unicode.IsControl(r):
			if r == '\t' || r == '\n' || r == '\r' {
				b.WriteByte(' ')
			}
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		case isChinese(r):
			b.WriteByte(' ')
			b.WriteRune(r)
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	// strip accents: decompose and drop combining marks
	decomposed := norm.NFD.String(b.String())
	var c strings.Builder
	c.Grow(len(decomposed))
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		c.WriteRune(r)
	}
	return strings.ToLower(c.String())
}

// wordpiece greedily matches the longest vocab piece at each position,
// continuing with "##". An unknown word becomes a single [UNK].
func (l *Local) wordpiece(word string, out []int32) []int32 {
	runes := []rune(word)
	if len(runes) > maxInputCharsPerWord {
		return append(out, l.unk)
	}
	start := 0
	for start < len(runes) {
		end := len(runes)
		matched := int32(-1)
		for end > start {
			piece := string(runes[start:end])
			if start > 0 {
				piece = "##" + piece
			}
			if id, ok := l.ids[piece]; ok {
				matched = id
				break
			}
			end--
		}
		if matched < 0 {
			return append(out, l.unk)
		}
		out = append(out, matched)
		start = end
	}
	return out
}

// isPunc reports whether r is split out as its own token: all ASCII
// punctuation/symbols, plus Unicode punctuation categories.
func isPunc(r rune) bool {
	if r < 128 {
		return (r >= 33 && r <= 47) || (r >= 58 && r <= 64) || (r >= 91 && r <= 96) || (r >= 123 && r <= 126)
	}
	return unicode.IsPunct(r)
}

// isChinese matches the CJK ranges the BERT tokenizer isolates.
func isChinese(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x20000 && r <= 0x2A6DF) ||
		(r >= 0x2A700 && r <= 0x2B73F) ||
		(r >= 0x2B740 && r <= 0x2B81F) ||
		(r >= 0x2B820 && r <= 0x2CEAF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0x2F800 && r <= 0x2FA1F)
}
