package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/encoding/simplifiedchinese"
	textunicode "golang.org/x/text/encoding/unicode"
)

const previewTextLimit = 96 << 10

type previewCode struct {
	language string
	tokens   []chroma.Token
}

func readPreviewText(ctx context.Context, r io.Reader, name string) (string, bool, bool) {
	b, err := io.ReadAll(io.LimitReader(probeReader{ctx, r}, previewTextLimit+1))
	if err != nil {
		return "", false, false
	}
	clipped := len(b) > previewTextLimit
	if clipped {
		b = b[:previewTextLimit]
	}
	var text string
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xfe}), bytes.HasPrefix(b, []byte{0xfe, 0xff}):
		if clipped {
			b = b[:len(b)&^1]
		}
		decoded, err := textunicode.UTF16(textunicode.LittleEndian, textunicode.ExpectBOM).NewDecoder().Bytes(b)
		if err != nil {
			return "", false, false
		}
		text = string(decoded)
	default:
		if clipped {
			start := len(b) - 1
			for start > len(b)-utf8.UTFMax && start >= 0 && !utf8.RuneStart(b[start]) {
				start--
			}
			if !utf8.FullRune(b[start:]) {
				b = b[:start]
			}
		}
		if utf8.Valid(b) {
			text = strings.TrimPrefix(string(b), "\ufeff")
		} else if textPreviewExtension(name) {
			for n := 0; n < utf8.UTFMax && n <= len(b); n++ {
				decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(b[:len(b)-n])
				if err == nil && !bytes.Contains(decoded, []byte("\ufffd")) {
					text = string(decoded)
					break
				}
				if !clipped {
					break
				}
			}
			if text == "" {
				return "", false, false
			}
		} else {
			return "", false, false
		}
	}
	if strings.ContainsRune(text, '\x00') || strings.IndexFunc(text, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' && r != '\f'
	}) >= 0 {
		return "", false, false
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return text, true, clipped
}

func textPreviewExtension(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt", ".text", ".log", ".csv", ".tsv", ".ini", ".conf", ".nfo", ".srt", ".vtt", ".ass":
		return true
	}
	return previewLexer(name, "") != nil
}

func previewLexer(name, text string) chroma.Lexer {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".svg", ".xhtml", ".plist":
		return lexers.Get("xml")
	}
	if lexer := lexers.Match(filepath.Base(name)); lexer != nil && lexer != lexers.Fallback && !strings.EqualFold(lexer.Config().Name, "plaintext") {
		return lexer
	}
	if strings.HasPrefix(text, "#!") {
		first, _, _ := strings.Cut(text, "\n")
		first = strings.ToLower(first)
		for _, script := range []string{"python", "bash", "zsh", "fish", "perl", "ruby", "node", "lua", "/sh"} {
			if strings.Contains(first, script) {
				switch script {
				case "/sh", "zsh":
					return lexers.Get("bash")
				case "node":
					return lexers.Get("javascript")
				default:
					return lexers.Get(script)
				}
			}
		}
	}
	return nil
}

func highlightPreview(ctx context.Context, name, text string) *previewCode {
	lexer := previewLexer(name, text)
	if lexer == nil {
		return nil
	}
	it, err := chroma.Coalesce(lexer).Tokenise(nil, text)
	if err != nil {
		return nil
	}
	code := &previewCode{language: lexer.Config().Name}
	for token := it(); token != chroma.EOF; token = it() {
		if ctx.Err() != nil || len(code.tokens) >= 18000 {
			return nil
		}
		code.tokens = append(code.tokens, token)
	}
	return code
}

func (code *previewCode) spans(theme *ui.Theme) []ui.Span {
	spans := make([]ui.Span, 0, len(code.tokens))
	for _, token := range code.tokens {
		span := ui.Span{Text: token.Value}
		switch t := token.Type; {
		case t.InCategory(chroma.Comment):
			span.Style = s.Of(s.TextColor(theme.TextMuted), s.Italic(true))
		case t.InCategory(chroma.Keyword), t == chroma.NameTag:
			span.Style = s.Of(s.TextColor(theme.Accent.Mix(theme.Text, .22)), s.FontWeight(650))
		case t.InSubCategory(chroma.LiteralString):
			span.Style = s.TextColor(theme.Success.Mix(theme.Text, .37))
		case t.InSubCategory(chroma.LiteralNumber), t == chroma.NameConstant:
			span.Style = s.TextColor(theme.Warning.Mix(theme.Text, .52))
		case t == chroma.NameFunction, t == chroma.NameClass, t == chroma.NameAttribute, t == chroma.NameBuiltin:
			span.Style = s.TextColor(theme.Accent.Mix(theme.Text, .52))
		case t == chroma.Operator, t == chroma.Punctuation:
			span.Style = s.TextColor(theme.Text.Mix(theme.TextMuted, .46))
		}
		spans = append(spans, span)
	}
	return spans
}
