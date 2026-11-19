package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Person is someone credited on items: an actor, director, author, artist…
type Person struct {
	ID         ID
	Name       string
	SortName   string
	Overview   string
	BirthDate  *time.Time
	DeathDate  *time.Time
	BirthPlace string
	// Gender is the person's gender, when known.
	Gender Gender
	// Aliases are other names of the person: former names, readings,
	// romanizations, translations. They match the person as the name does.
	Aliases     []PersonAlias
	ExternalIDs map[Provider]string
	// DetailsFetchedAt is when the person's biography was last asked of
	// the discovery providers; nil until then.
	DetailsFetchedAt *time.Time
}

// Validate checks the person's invariants.
func (p *Person) Validate() error {
	switch {
	case p.ID.IsZero() || p.Name == "":
		return fmt.Errorf("%w: person requires ID and name", ErrInvalid)
	case !p.Gender.Valid():
		return fmt.Errorf("%w: person %s has unknown gender %q", ErrInvalid, p.ID, p.Gender)
	}
	for _, a := range p.Aliases {
		if strings.TrimSpace(a.Name) == "" {
			return fmt.Errorf("%w: person %s has an empty alias", ErrInvalid, p.ID)
		}
	}
	return nil
}

// Gender is a person's gender.
type Gender string

// Genders; empty is unknown.
const (
	GenderUnknown Gender = ""
	GenderFemale  Gender = "female"
	GenderMale    Gender = "male"
)

// Valid reports whether g is a known gender.
func (g Gender) Valid() bool { return g == GenderUnknown || g == GenderFemale || g == GenderMale }

// PersonAlias is another name of a person.
type PersonAlias struct {
	Name string
	// Language is the language or script of the name (BCP 47), empty when
	// unknown.
	Language string
}

// AddAlias adds name as an alias unless it is already the person's name
// or one of its aliases, ignoring case.
func (p *Person) AddAlias(a PersonAlias) {
	if a.Name == "" || strings.EqualFold(a.Name, p.Name) {
		return
	}
	for _, b := range p.Aliases {
		if strings.EqualFold(a.Name, b.Name) {
			return
		}
	}
	p.Aliases = append(p.Aliases, a)
}

// SingleWordName reports whether a name is one word of a Latin script,
// too ambiguous to match people by: such names take part in matching only
// by external ID.
func SingleWordName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t・·") {
		return false
	}
	for _, r := range name {
		if r > unicode.MaxLatin1 {
			return false
		}
	}
	return true
}

// CreditKind is the role in which a person is credited.
type CreditKind string

// Credit kinds.
const (
	CreditActor     CreditKind = "actor"
	CreditGuestStar CreditKind = "guest_star"
	CreditDirector  CreditKind = "director"
	CreditWriter    CreditKind = "writer"
	CreditProducer  CreditKind = "producer"
	CreditCreator   CreditKind = "creator"
	CreditComposer  CreditKind = "composer"
	CreditConductor CreditKind = "conductor"
	CreditLyricist  CreditKind = "lyricist"
	CreditArtist    CreditKind = "artist"
	CreditAuthor    CreditKind = "author"
	CreditNarrator  CreditKind = "narrator"
	CreditOther     CreditKind = "other"
)

// CreditKinds lists every credit kind.
var CreditKinds = []CreditKind{
	CreditActor, CreditGuestStar, CreditDirector, CreditWriter, CreditProducer, CreditCreator,
	CreditComposer, CreditConductor, CreditLyricist, CreditArtist, CreditAuthor, CreditNarrator, CreditOther,
}

// Valid reports whether k is a known credit kind.
func (k CreditKind) Valid() bool { return slices.Contains(CreditKinds, k) }

// Credit links a person to an item.
type Credit struct {
	ItemID   ID
	PersonID ID
	Kind     CreditKind
	// Role is the character played, or a more specific job title.
	Role  string
	Order int // billing order, ascending
}

// Validate checks the credit's invariants.
func (c *Credit) Validate() error {
	switch {
	case c.ItemID.IsZero() || c.PersonID.IsZero():
		return fmt.Errorf("%w: credit requires item and person", ErrInvalid)
	case !c.Kind.Valid():
		return fmt.Errorf("%w: unknown credit kind %q", ErrInvalid, c.Kind)
	}
	return nil
}
