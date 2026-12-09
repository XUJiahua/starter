// Package listquery applies finite compiled query declarations to an already scoped relation.
// It does not authorize, interpret module manifests, or read identity hints.
package listquery

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrInvalid = errors.New("invalid list query")

type Query struct {
	Limit, Offset      int
	Q, Sort, Direction string
	Filters            map[string]string
}

// Meta describes one authorized page. Count is the number of authorized, filtered rows up to
// CountLimit; CountCapped reports that more exist. Count is display-only: paging uses HasMore.
type Meta struct {
	Limit       int  `json:"limit"`
	Offset      int  `json:"offset"`
	HasMore     bool `json:"hasMore"`
	Count       int  `json:"count"`
	CountCapped bool `json:"countCapped"`
}

// CountLimit bounds the rows read to count a list, independent of table size.
const CountLimit = 1000

type Filter struct {
	Column, Kind string
	Values       []string
}
type Spec struct {
	Search  []string
	Sort    map[string]string
	Filters map[string]Filter
	// CountLimit overrides the package CountLimit (tests only); zero uses the default.
	CountLimit int
}

var columnName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func validSpec(spec Spec) bool {
	if spec.Sort["id"] != "id" {
		return false
	}
	for _, column := range spec.Search {
		if !columnName.MatchString(column) {
			return false
		}
	}
	for _, column := range spec.Sort {
		if !columnName.MatchString(column) {
			return false
		}
	}
	for _, filter := range spec.Filters {
		if !columnName.MatchString(filter.Column) || (filter.Kind != "enum" && filter.Kind != "boolean") || (filter.Kind == "enum" && len(filter.Values) == 0) {
			return false
		}
	}
	return true
}
func Parse(raw string, spec Spec) (Query, error) {
	q := Query{Limit: 20, Filters: map[string]string{}}
	parameters, err := url.ParseQuery(raw)
	if err != nil || !validSpec(spec) {
		return q, ErrInvalid
	}
	for key, values := range parameters {
		if len(values) != 1 {
			return q, ErrInvalid
		}
		value := values[0]
		switch key {
		case "limit":
			q.Limit, err = strconv.Atoi(value)
		case "offset":
			q.Offset, err = strconv.Atoi(value)
		case "q":
			q.Q = value
		case "sort":
			if value == "" {
				return q, ErrInvalid
			}
			q.Sort = value
		case "direction":
			if value == "" {
				return q, ErrInvalid
			}
			q.Direction = value
		default:
			field, ok := strings.CutPrefix(key, "filter.")
			if !ok {
				return q, ErrInvalid
			}
			if _, ok := spec.Filters[field]; !ok {
				return q, ErrInvalid
			}
			q.Filters[field] = value
		}
		if err != nil {
			return q, ErrInvalid
		}
	}
	if err = validate(q, spec); err != nil {
		return q, err
	}
	return q, nil
}
func validate(q Query, spec Spec) error {
	if !validSpec(spec) || q.Limit < 1 || q.Limit > 100 || q.Offset < 0 || q.Offset > 100000 || !utf8.ValidString(q.Q) || len([]rune(q.Q)) > 100 || strings.TrimSpace(q.Q) != q.Q {
		return ErrInvalid
	}
	for _, r := range q.Q {
		if unicode.IsControl(r) {
			return ErrInvalid
		}
	}
	if q.Q != "" && len(spec.Search) == 0 {
		return ErrInvalid
	}
	sort := q.Sort
	if sort == "" {
		sort = "id"
	}
	if _, ok := spec.Sort[sort]; !ok {
		return ErrInvalid
	}
	if q.Direction != "" && q.Direction != "asc" && q.Direction != "desc" {
		return ErrInvalid
	}
	for key, value := range q.Filters {
		filter, ok := spec.Filters[key]
		if !ok {
			return ErrInvalid
		}
		if filter.Kind == "boolean" {
			if value != "true" && value != "false" {
				return ErrInvalid
			}
		} else {
			found := false
			for _, allowed := range filter.Values {
				found = found || value == allowed
			}
			if !found {
				return ErrInvalid
			}
		}
	}
	return nil
}

// Page never counts unscoped rows. One extra authorized row determines hasMore; the count uses the
// same scoped, filtered query bounded to CountLimit+1 rows.
// ponytail: rows and count are two statements, so a concurrent write may make them differ by a few
// rows under READ COMMITTED; the count is display-only. A shared read-only snapshot is the upgrade path.
func Page[T any](scoped *gorm.DB, q Query, spec Spec) ([]T, Meta, error) {
	meta := Meta{Limit: q.Limit, Offset: q.Offset}
	if err := validate(q, spec); err != nil {
		return nil, meta, err
	}
	query := scoped
	if q.Q != "" {
		predicates := []string{}
		args := []any{}
		function := ""
		switch query.Dialector.Name() {
		case "sqlite":
			function = "instr"
		case "postgres":
			function = "strpos"
		default:
			return nil, meta, ErrInvalid
		}
		for _, column := range spec.Search {
			predicates = append(predicates, function+"(?,?) > 0")
			args = append(args, clause.Column{Name: column}, q.Q)
		}
		query = query.Where("("+strings.Join(predicates, " OR ")+")", args...)
	}
	for field, value := range q.Filters {
		filter := spec.Filters[field]
		var typed any = value
		if filter.Kind == "boolean" {
			typed = value == "true"
		}
		query = query.Where(clause.Eq{Column: clause.Column{Name: filter.Column}, Value: typed})
	}
	limit := spec.CountLimit
	if limit <= 0 {
		limit = CountLimit
	}
	var counted int64
	bounded := query.Session(&gorm.Session{}).Model(new(T)).Select("1").Limit(limit + 1)
	if err := scoped.Session(&gorm.Session{NewDB: true}).Table("(?) AS counted", bounded).Count(&counted).Error; err != nil {
		return nil, meta, err
	}
	meta.Count, meta.CountCapped = int(counted), int(counted) > limit
	if meta.CountCapped {
		meta.Count = limit
	}
	sort := q.Sort
	if sort == "" {
		sort = "id"
	}
	column := spec.Sort[sort]
	desc := q.Direction == "desc"
	query = query.Order(clause.OrderByColumn{Column: clause.Column{Name: column}, Desc: desc})
	if column != "id" {
		query = query.Order(clause.OrderByColumn{Column: clause.Column{Name: "id"}, Desc: desc})
	}
	rows := []T{}
	err := query.Limit(q.Limit + 1).Offset(q.Offset).Find(&rows).Error
	if len(rows) > q.Limit {
		meta.HasMore = true
		rows = rows[:q.Limit]
	}
	return rows, meta, err
}
