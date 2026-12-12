package zhconv

import (
	"bufio"
	"compress/gzip"
	"embed"
	"fmt"
	"strings"
)

//go:embed data/*.txt.gz
var data embed.FS

// Direction is a conversion's direction.
type Direction int

const (
	// ToTraditional converts Simplified characters to Traditional ones.
	ToTraditional Direction = iota
	// ToSimplified converts Traditional characters to Simplified ones.
	ToSimplified
)

// Converter converts text in a direction.
type Converter struct {
	table   map[string]string
	longest int
}

// New returns a converter in a direction, reading its dictionaries.
func New(d Direction) (*Converter, error) {
	files := []string{"STPhrases", "STCharacters"}
	if d == ToSimplified {
		files = []string{"TSPhrases", "TSCharacters"}
	}
	c := &Converter{table: map[string]string{}}
	for _, name := range files {
		if err := c.read(name); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// read adds a dictionary's words, those of the dictionaries read before
// taking precedence.
func (c *Converter) read(name string) error {
	f, err := data.Open("data/" + name + ".txt.gz")
	if err != nil {
		return fmt.Errorf("dictionary %s: %w", name, err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("dictionary %s: %w", name, err)
	}
	sc := bufio.NewScanner(z)
	for sc.Scan() {
		word, conversions, ok := strings.Cut(sc.Text(), "\t")
		if !ok || word == "" {
			continue
		}
		to, _, _ := strings.Cut(conversions, " ")
		if _, seen := c.table[word]; seen || to == "" {
			continue
		}
		c.table[word] = to
		c.longest = max(c.longest, len([]rune(word)))
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("dictionary %s: %w", name, err)
	}
	return nil
}

// Convert returns text converted: at each position the longest word of
// the dictionaries, or the character as it is.
func (c *Converter) Convert(text string) string {
	runes := []rune(text)
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(runes); {
		n := min(c.longest, len(runes)-i)
		for ; n > 0; n-- {
			if to, ok := c.table[string(runes[i:i+n])]; ok {
				b.WriteString(to)
				break
			}
		}
		if n == 0 {
			b.WriteRune(runes[i])
			n = 1
		}
		i += n
	}
	return b.String()
}
