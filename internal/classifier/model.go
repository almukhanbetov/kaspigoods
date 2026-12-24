// Package classifier imports external category classifiers (Kaspi API, Google Product Taxonomy,
// JSON/CSV/XML/XLSX files), validates them (duplicates, missing parents, cycles), stores them as
// external_categories, matches them against the internal tree and adopts them into categories.
package classifier

import "sort"

// Locales supported by the catalog.
var Locales = []string{"ru", "kk", "en"}

// IsLocale reports whether l is a catalog locale.
func IsLocale(l string) bool {
	for _, x := range Locales {
		if x == l {
			return true
		}
	}
	return false
}

// Node is one category of an external classifier as read from the source.
type Node struct {
	Code       string            `json:"code"`
	ParentCode string            `json:"parent_code,omitempty"`
	Names      map[string]string `json:"names"`
	SortOrder  int               `json:"sort_order,omitempty"`
	Extra      map[string]any    `json:"extra,omitempty"`
	// Line is the position in the source (line, row or element number) for error reports.
	Line int `json:"-"`

	// Computed by Validate.
	Level     int      `json:"-"`
	PathCodes []string `json:"-"`
	IsLeaf    bool     `json:"-"`
}

// Name returns the name in the first available locale of prefs, then ru, en, kk.
func (n Node) Name(prefs ...string) string {
	for _, l := range append(prefs, "ru", "en", "kk") {
		if v := n.Names[l]; v != "" {
			return v
		}
	}
	return ""
}

// Severity of a validation or import issue.
type Severity string

const (
	Warning Severity = "warning"
	Error   Severity = "error"
	Fatal   Severity = "fatal"
)

// Issue codes (stored in import_errors.error_code).
const (
	IssueEmptyCode          = "EMPTY_CODE"
	IssueNameMissing        = "NAME_MISSING"
	IssueNameRuMissing      = "NAME_RU_MISSING"
	IssueUnknownLocale      = "UNKNOWN_LOCALE"
	IssueDuplicateIdentical = "DUPLICATE_IDENTICAL"
	IssueDuplicateCode      = "DUPLICATE_CODE"
	IssueSelfParent         = "SELF_PARENT"
	IssueParentNotFound     = "PARENT_NOT_FOUND"
	IssueCycle              = "CYCLE"
	IssueParentRejected     = "PARENT_REJECTED"
	IssueTooDeep            = "TOO_DEEP"
	IssueDuplicateSibling   = "DUPLICATE_SIBLING_NAME"
	IssueParse              = "PARSE_ERROR"
	IssueNeedsReview        = "SOURCE_CHANGE_NEEDS_REVIEW"
	IssuePossibleDuplicate  = "POSSIBLE_DUPLICATE_CATEGORY"
)

// Issue is a problem found in the source data.
type Issue struct {
	Severity     Severity `json:"severity"`
	Code         string   `json:"code"`
	Message      string   `json:"message"`
	ExternalCode string   `json:"external_code,omitempty"`
	Line         int      `json:"line,omitempty"`
	Field        string   `json:"field,omitempty"` // source field (product import)
	Value        string   `json:"value,omitempty"` // source value; restricted values are masked by the importer
}

// Issues is a list of issues with helpers.
type Issues []Issue

// Count returns the number of issues of the severity.
func (is Issues) Count(s Severity) int {
	n := 0
	for _, i := range is {
		if i.Severity == s {
			n++
		}
	}
	return n
}

// ByCode counts issues per code.
func (is Issues) ByCode() map[string]int {
	m := map[string]int{}
	for _, i := range is {
		m[i.Code]++
	}
	return m
}

// SortByLevel orders nodes parents-first (stable by sort order, then code).
func SortByLevel(nodes []Node) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].Level != nodes[j].Level {
			return nodes[i].Level < nodes[j].Level
		}
		if nodes[i].SortOrder != nodes[j].SortOrder {
			return nodes[i].SortOrder < nodes[j].SortOrder
		}
		return nodes[i].Code < nodes[j].Code
	})
}
