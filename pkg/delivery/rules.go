// Package delivery holds Delivery Rules, which decide the File Type each of a
// book's Files reaches a reader as (ADR 0011), and the resolver that applies
// them.
package delivery

import (
	"fmt"
	"slices"

	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/models"
)

// builtInOrder ranks the built-in File Types in Shisho's built-in rules.
// The audiobook File Types come last, but they compete only with each other,
// and M4B comes before MP3.
var builtInOrder = []string{
	models.FileTypeEPUB,
	models.FileTypeKePub,
	models.FileTypeAZW3,
	models.FileTypeMOBI,
	models.FileTypeCBZ,
	models.FileTypePDF,
	models.FileTypeM4B,
	models.FileTypeMP3,
}

// BuiltInRules are Shisho's built-in Delivery Rules: every File Type
// delivered as itself. A KePub goes as itself too: it is a valid EPUB that
// other readers open, and a Kobo it is copied to by hand keeps what KePub is
// for. A user's default follows them until edited, so a change here reaches
// every user who never customized theirs.
func BuiltInRules() []Rule {
	return AsItself(builtInOrder...)
}

// AsItself returns a rule delivering each of fileTypes as itself, in order.
func AsItself(fileTypes ...string) []Rule {
	rules := make([]Rule, 0, len(fileTypes))
	for _, fileType := range fileTypes {
		rules = append(rules, Rule{SourceFileType: fileType, DeliveredFileType: fileType})
	}
	return rules
}

// RulesError is the error Validate returns. It says why a customized list
// was refused, in a sentence a user can act on.
type RulesError struct {
	Reason string
}

func (e *RulesError) Error() string {
	return e.Reason
}

// Validate checks a customized list: it can't be empty, has at most one
// rule per source File Type, and each rule's source is a built-in File Type
// that reaches its delivered File Type. A rule naming an audio Conversion
// is refused where ffmpeg, which runs it, is missing (ADR 0036).
func Validate(rules []Rule) error {
	if len(rules) == 0 {
		return &RulesError{Reason: "Delivery Rules need at least one rule."}
	}
	seen := map[string]bool{}
	for _, rule := range rules {
		if !models.IsBuiltInFileType(rule.SourceFileType) {
			return &RulesError{Reason: fmt.Sprintf("%q is not a File Type Shisho can deliver.", rule.SourceFileType)}
		}
		if seen[rule.SourceFileType] {
			return &RulesError{Reason: fmt.Sprintf("Delivery Rules can have only one rule for %s.", models.FileTypeLabel(rule.SourceFileType))}
		}
		seen[rule.SourceFileType] = true
		if _, ok := models.ConversionChain(rule.SourceFileType, rule.DeliveredFileType); !ok {
			if (models.ConversionStep{From: rule.SourceFileType, To: rule.DeliveredFileType}).NeedsFFmpeg() && !ffmpeg.Available() {
				return &RulesError{Reason: fmt.Sprintf("%s can't be delivered as %s on this server: converting audio needs ffmpeg, which isn't installed.",
					models.FileTypeLabel(rule.SourceFileType), models.FileTypeLabel(rule.DeliveredFileType))}
			}
			return &RulesError{Reason: fmt.Sprintf("%s can't be delivered as %q.", models.FileTypeLabel(rule.SourceFileType), rule.DeliveredFileType)}
		}
	}
	return nil
}

// DeliveringRules returns the rules with a path to their delivered File
// Type, the first for each source File Type, in rule order. A book
// is deliverable exactly when one of them delivers a main File of it, so
// listings filter on them in SQL before paging (BooksWithMainFiles). The
// result is never nil: listing filters read nil as "no filter", and rules
// that deliver nothing must match no book.
func DeliveringRules(rules []Rule) []Rule {
	delivering := []Rule{}
	for _, rule := range rules {
		if _, ok := models.ConversionChain(rule.SourceFileType, rule.DeliveredFileType); !ok {
			continue
		}
		if !slices.ContainsFunc(delivering, func(r Rule) bool { return r.SourceFileType == rule.SourceFileType }) {
			delivering = append(delivering, rule)
		}
	}
	return delivering
}

// SourceFileTypes returns the source File Types of DeliveringRules, in rule
// order, never nil.
func SourceFileTypes(rules []Rule) []string {
	types := []string{}
	for _, rule := range DeliveringRules(rules) {
		types = append(types, rule.SourceFileType)
	}
	return types
}
