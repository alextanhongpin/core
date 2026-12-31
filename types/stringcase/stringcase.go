package stringcase

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var (
	// In Go, the "s" in a plural initialism or acronym should be lowercase
	// (e.g., IDs, URLs, JSONs), keeping the base initialism fully uppercase
	DefaultInitialisms = strings.Fields("API APIs ASCII ASCIIs CPU CPUs CSS DNS EOF EOFs GUID GUIDs HTML HTMLs HTTP HTTPS HTTPs ID IDs IP IPs JSON JSONs LHS QPS RAM RAMs RHS RPC RPCs SLA SLAs SMTP SMTPs SQL SQLs SSH SSHs TCP TCPs TLS TTL TTLs UDP UDPs UI UID UIDs UIs URI URIs URL URLs UTF8 UTF8s UUID UUIDs VM VMs XML XMLs XSRF XSRFs XSS")
	tokenizer          = NewTokenizer(DefaultInitialisms...)
)

// ToKebab converts a string to kebab-case.
func ToKebab(s string) string {
	return tokenizer.Kebab(s)
}

// ToSnake converts a string to snake_case.
func ToSnake(s string) string {
	return tokenizer.Snake(s)
}

// ToCamel converts a string to camelCase.
func ToCamel(s string) string {
	return tokenizer.Camel(s)
}

// ToPascal converts a string to PascalCase.
func ToPascal(s string) string {
	return tokenizer.Pascal(s)
}

// ToTitle converts a string to Title Case.
func ToTitle(s string) string {
	return tokenizer.Title(s)
}

// Tokenizer splits identifiers and phrases into lowercase words, keeping
// configured initialisms such as "ID" or "HTTP" as single words, and
// rejoins them in a chosen case.
type Tokenizer struct {
	initialisms  []string
	lowerToUpper map[string]string
}

// NewTokenizer returns a Tokenizer for the given case-sensitive initialisms.
// When two initialisms differ only by case, such as "HTTPS" and "HTTPs",
// output uses the first.
func NewTokenizer(initialisms ...string) *Tokenizer {
	m := make(map[string]string)
	for _, i := range initialisms {
		k := strings.ToLower(i)
		if _, ok := m[k]; !ok {
			m[k] = i
		}
	}

	return &Tokenizer{
		initialisms:  initialisms,
		lowerToUpper: m,
	}
}

// Title joins the words with spaces, writing initialisms in upper case and
// capitalizing other words.
func (t *Tokenizer) Title(text string) string {
	caser := cases.Title(language.English)
	var result []string
	for _, token := range t.Tokenize(text) {
		upper, ok := t.lowerToUpper[token]
		if ok {
			result = append(result, upper)
		} else {
			result = append(result, caser.String(token))
		}
	}

	return strings.Join(result, " ")
}

// Pascal joins the words without separators, writing initialisms in upper
// case and capitalizing other words.
func (t *Tokenizer) Pascal(text string) string {
	var result []string
	for _, token := range t.Tokenize(text) {
		upper, ok := t.lowerToUpper[token]
		if ok {
			result = append(result, upper)
		} else {
			result = append(result, uppercaseFirst(token))
		}
	}

	return strings.Join(result, "")
}

// Camel is like Pascal but leaves the first word in lower case.
func (t *Tokenizer) Camel(text string) string {
	var result []string
	for _, token := range t.Tokenize(text) {
		if len(result) == 0 {
			result = append(result, token)
			continue
		}

		upper, ok := t.lowerToUpper[token]
		if ok {
			result = append(result, upper)
		} else {
			result = append(result, uppercaseFirst(token))
		}
	}

	return strings.Join(result, "")
}

// Snake joins the lowercase words with underscores.
func (t *Tokenizer) Snake(text string) string {
	return strings.Join(t.Tokenize(text), "_")
}

// Kebab joins the lowercase words with hyphens.
func (t *Tokenizer) Kebab(text string) string {
	return strings.Join(t.Tokenize(text), "-")
}

// Tokenize returns the lowercase words of text.
func (t *Tokenizer) Tokenize(text string) []string {
	return Tokenize(text, t.initialisms)
}

func uppercaseFirst(s string) string {
	if len(s) == 0 {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// Tokenize splits s into lowercase words. Characters other than letters and
// digits separate words; within a word it splits at case and digit
// boundaries, preferring the split that matches the most initialisms.
func Tokenize(s string, initialisms []string) []string {
	// Replace all special characters with space.
	s = strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) || unicode.IsLetter(r) {
			return r
		}
		return ' '
	}, s)
	var words []string
	for c := range strings.FieldsSeq(s) {
		for _, word := range segment(c, initialisms) {
			if slices.Contains(initialisms, word) {
				words = append(words, strings.ToLower(word))
				continue
			}
			bounds := splitBoundary(word)
			for _, b := range bounds {
				words = append(words, strings.ToLower(b))
			}
		}
	}
	return words
}

// item is a word with initialisms taken off its ends: s[start:end] is left,
// and the words around it are chained through parent.
type item struct {
	parent     *item
	word       string // taken off by this step
	prefix     bool   // word came from the front
	start, end int
	count      int // words taken off
}

// tokens returns the words taken off, in order, around the rest of s.
func (it *item) tokens(rest string) []string {
	var before, after []string
	for i := it; i.parent != nil; i = i.parent {
		if i.prefix {
			before = append(before, i.word)
		} else {
			after = append(after, i.word)
		}
	}
	slices.Reverse(before)
	if rest != "" {
		before = append(before, rest)
	}
	return append(before, after...)
}

// segment takes initialisms off both ends of s and returns the split with the
// most initialisms, or the first one found if several have as many. Different
// orders of taking the same words lead to the same rest, so each rest is
// visited once per word count. Without that, the work doubles with every
// initialism in s.
func segment(s string, initialisms []string) []string {
	type state struct{ start, end, count int }
	seen := make(map[state]bool)
	q := []*item{{end: len(s)}}
	push := func(it *item) {
		k := state{it.start, it.end, it.count}
		if !seen[k] {
			seen[k] = true
			q = append(q, it)
		}
	}

	bestScore := -1
	var best *item
	for len(q) > 0 {
		it := q[0]
		q = q[1:]
		rest := s[it.start:it.end]
		// The number of words taken off decides. Then a rest that is itself an
		// initialism beats no rest, which beats any other rest.
		score := 3 * it.count
		if slices.Contains(initialisms, rest) {
			score += 2
		} else if rest == "" {
			score++
		}
		if score > bestScore {
			bestScore, best = score, it
		}
		for _, d := range initialisms {
			if d == "" {
				continue
			}
			if after, ok := strings.CutPrefix(rest, d); ok && isValidAfter(after, initialisms) {
				push(&item{parent: it, word: d, prefix: true, start: it.start + len(d), end: it.end, count: it.count + 1})
			}
			if strings.HasSuffix(rest, d) {
				push(&item{parent: it, word: d, start: it.start, end: it.end - len(d), count: it.count + 1})
			}
		}
	}
	return best.tokens(s[best.start:best.end])
}

// isValidAfter reports whether s can follow an initialism: it is empty,
// starts with another initialism or a digit, or starts with an upper-case
// letter followed by a lower-case letter or digit.
func isValidAfter(s string, initialisms []string) bool {
	for _, i := range initialisms {
		if strings.HasPrefix(s, i) {
			return true
		}
	}
	if s == "" {
		return true
	}
	first, size := utf8.DecodeRuneInString(s)
	if !unicode.IsUpper(first) && !unicode.IsDigit(first) {
		return false
	}
	if size == len(s) {
		return true
	}
	second, _ := utf8.DecodeRuneInString(s[size:])
	return unicode.IsLower(second) || unicode.IsDigit(second)
}

// 1. digits followed by uppercase, e.g. 1990Year, spilt at 1990<split>Year
// 2. lowercase followed by uppercase, e.g. apiServer, split at api<split>Server
// 3. two uppercase followed by lowercase, e.g. HTTPSServer, split at HTTPS<split>Server.
// 4. an uppercase followed by digit, initialism doesn't mix with digits, e.g. UserID1, split at UserID<split>1
var re = regexp.MustCompile(`([0-9][A-Z]|[a-z][A-Z]|[A-Z][A-Z][a-z]|[A-Z][0-9])`)

func splitBoundary(s string) []string {
	s = re.ReplaceAllStringFunc(s, func(s string) string {
		return s[:1] + " " + s[1:]
	})
	return strings.Fields(s)
}
