package organize

import (
	"strconv"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// The default JAV formats: a folder per work under its maker's, the file
// named by its code and variant, as libs/jav reads them back.
const (
	DefaultJAVFolderFormat = "{Maker}/{Code}"
	DefaultJAVFileFormat   = "{Code}{Variant}{Part}"
)

// JAV is what names a JAV work's folder and files.
type JAV struct {
	// Code is the work's code in its display form.
	Code          string
	Title         string
	OriginalTitle string
	Maker         string
	Label         string
	Series        string
	Actresses     []string
	ReleaseDate   time.Time
}

// JAVFile is what names one file of a JAV work.
type JAVFile struct {
	Variant core.Variant
	// Part is the file's part number, from 1; 0 for a work of one file.
	Part    int
	Quality string
}

// JAVFolder names the folder of a JAV work with format; a work without a
// maker goes straight into the library.
func JAVFolder(n Naming, format string, j JAV) string {
	return joinComponents(format, javTokens(j, JAVFile{}), n.cleaning(), true)
}

// JAVFileName names a JAV work's file, without its extension, with format.
func JAVFileName(n Naming, format string, j JAV, f JAVFile) string {
	return joinComponents(format, javTokens(j, f), n.cleaning(), false)
}

func joinComponents(format string, h handlers, c charCleaning, folder bool) string {
	var components []string
	for _, p := range splitPattern(format) {
		s := replaceTokens(p, h, c)
		if folder {
			s = CleanFolderName(s)
		} else {
			s = strings.TrimRight(collapseSeparators(strings.TrimSpace(s)), " ._")
		}
		s = replaceReservedDeviceNames(s)
		if strings.TrimSpace(s) != "" {
			components = append(components, s)
		}
	}
	return strings.Join(components, "/")
}

func javTokens(j JAV, f JAVFile) handlers {
	h := handlers{}
	h.set("{Code}", func(tokenMatch) string { return j.Code })
	h.set("{Title}", func(t tokenMatch) string { return truncate(j.Title, t.customFormat) })
	h.set("{Original Title}", func(t tokenMatch) string { return truncate(j.OriginalTitle, t.customFormat) })
	h.set("{Maker}", func(tokenMatch) string { return j.Maker })
	h.set("{Label}", func(tokenMatch) string { return j.Label })
	h.set("{Series}", func(t tokenMatch) string { return truncate(j.Series, t.customFormat) })
	h.set("{Actresses}", func(t tokenMatch) string { return truncate(strings.Join(j.Actresses, ", "), t.customFormat) })
	h.set("{Release Date}", func(tokenMatch) string {
		if j.ReleaseDate.IsZero() {
			return ""
		}
		return j.ReleaseDate.Format(time.DateOnly)
	})
	h.set("{Release Year}", func(tokenMatch) string {
		if j.ReleaseDate.IsZero() {
			return ""
		}
		return strconv.Itoa(j.ReleaseDate.Year())
	})
	h.set("{Variant}", func(tokenMatch) string { return variantSuffix(f.Variant) })
	h.set("{Part}", func(tokenMatch) string {
		if f.Part == 0 {
			return ""
		}
		return "-cd" + strconv.Itoa(f.Part)
	})
	h.set("{Quality Title}", func(tokenMatch) string { return f.Quality })
	return h
}

// variantSuffix writes a variant as libs/jav reads it from a name: -C for
// Chinese hard subtitles, then -leak for a leak or -U for a crack.
func variantSuffix(v core.Variant) string {
	var s string
	if strings.HasPrefix(v.HardSubLanguage, "zh") {
		s = "-C"
	}
	switch v.Uncensored {
	case core.UncensoredLeak:
		s += "-leak"
	case core.UncensoredCrack:
		s += "-U"
	}
	return s
}
