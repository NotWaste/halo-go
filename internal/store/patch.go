package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/pmezard/go-difflib/difflib"
)

type ContentPatchLog struct {
	ID                  int32          `gorm:"column:id;primaryKey"`
	PostID              sql.NullInt32  `gorm:"column:post_id"`
	Version             int32          `gorm:"column:version"`
	Status              sql.NullInt32  `gorm:"column:status"`
	SourceID            int32          `gorm:"column:source_id"`
	ContentDiff         sql.NullString `gorm:"column:content_diff"`
	OriginalContentDiff sql.NullString `gorm:"column:original_content_diff"`
	PublishTime         sql.NullTime   `gorm:"column:publish_time"`
	CreateTime          sql.NullTime   `gorm:"column:create_time"`
	UpdateTime          sql.NullTime   `gorm:"column:update_time"`
}

func (ContentPatchLog) TableName() string { return "content_patch_logs" }

// BaseVersion is the patch version that stores full text; later versions store deltas against it.
const BaseVersion = 1

// Delta mirrors java-diff-utils AbstractDelta as serialized by legacy PatchUtils.
type Delta struct {
	Source Chunk  `json:"source"`
	Target Chunk  `json:"target"`
	Type   string `json:"type"` // CHANGE, DELETE, INSERT
}

type Chunk struct {
	Position       int      `json:"position"`
	Lines          []string `json:"lines"`
	ChangePosition []int    `json:"changePosition"`
}

// breakLines matches PatchUtils.breakLine: blank text has no lines, otherwise split on '\n' only.
func breakLines(s string) []string {
	if javaBlank(s) {
		return nil
	}
	return strings.Split(s, "\n")
}

// javaBlank is commons-lang StringUtils.isBlank, i.e. every rune is Java Character.isWhitespace.
func javaBlank(s string) bool {
	for _, r := range s {
		if !javaWhitespace(r) {
			return false
		}
	}
	return true
}

func javaWhitespace(r rune) bool {
	switch {
	case r == '\u00A0' || r == '\u2007' || r == '\u202F':
		return false
	case r >= '\t' && r <= '\r' || r >= 0x1C && r <= 0x1F:
		return true
	}
	return unicode.In(r, unicode.Zs, unicode.Zl, unicode.Zp)
}

// ApplyPatch restores text from a legacy delta JSON against the base (version 1) text.
func ApplyPatch(deltaJSON, base string) (string, error) {
	var deltas []Delta
	if err := json.Unmarshal([]byte(deltaJSON), &deltas); err != nil {
		return "", fmt.Errorf("decode patch: %w", err)
	}
	lines := slices.Clone(breakLines(base))
	// java-diff-utils sorts by source position, then applies from the last delta backwards.
	slices.SortStableFunc(deltas, func(a, b Delta) int { return a.Source.Position - b.Source.Position })
	for i := len(deltas) - 1; i >= 0; i-- {
		d := deltas[i]
		pos, n := d.Source.Position, len(d.Source.Lines)
		if pos < 0 || pos+n > len(lines) || !slices.Equal(lines[pos:pos+n], d.Source.Lines) {
			return "", fmt.Errorf("patch does not match base at line %d", pos)
		}
		switch d.Type {
		case "CHANGE", "DELETE", "INSERT":
			lines = slices.Concat(lines[:pos], d.Target.Lines, lines[pos+n:])
		default:
			return "", fmt.Errorf("unsupported delta type %q", d.Type)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// DiffPatch builds a legacy delta JSON that turns base into revised, line by line.
// It need not be byte-identical to java-diff-utils output; Java only verifies source lines and applies.
func DiffPatch(base, revised string) (string, error) {
	a, b := breakLines(base), breakLines(revised)
	m := difflib.NewMatcher(a, b)
	deltas := []Delta{}
	for _, op := range m.GetOpCodes() {
		var typ string
		switch op.Tag {
		case 'r':
			typ = "CHANGE"
		case 'd':
			typ = "DELETE"
		case 'i':
			typ = "INSERT"
		default:
			continue
		}
		deltas = append(deltas, Delta{
			Source: Chunk{Position: op.I1, Lines: append([]string{}, a[op.I1:op.I2]...)},
			Target: Chunk{Position: op.J1, Lines: append([]string{}, b[op.J1:op.J2]...)},
			Type:   typ,
		})
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // keep HTML readable like Jackson output
	if err := enc.Encode(deltas); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
