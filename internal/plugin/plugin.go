// Package plugin is the registry: every plugin brings a manifest
// (plugin.json, checked against manifest.schema.json) and registers what it
// adds. Nothing that is not declared in a manifest is accepted.
package plugin

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed manifest.schema.json
var schemaJSON []byte

type Text struct {
	De string `json:"de"`
	En string `json:"en"`
}

type Permission struct {
	Key     string `json:"key"`
	Label   Text   `json:"label"`
	Scope   string `json:"scope,omitempty"` // global (empty) or list
	Default bool   `json:"default,omitempty"`
}

// List reports a permission that applies inside one list.
func (p Permission) List() bool { return p.Scope == "list" }

type Setting struct {
	Key     string   `json:"key"`
	Type    string   `json:"type"`
	Label   Text     `json:"label"`
	Help    *Text    `json:"help,omitempty"`
	Min     *int     `json:"min,omitempty"`
	Max     *int     `json:"max,omitempty"`
	Options []Option `json:"options,omitempty"` // choice
	Default any      `json:"default"`
}

// Option is one value of a choice setting.
type Option struct {
	Value string `json:"value"`
	Label Text   `json:"label"`
}

func (s Setting) hasOption(v string) bool {
	for _, o := range s.Options {
		if o.Value == v {
			return true
		}
	}
	return false
}

type ListTypeDef struct {
	ID          string    `json:"id"`
	Label       Text      `json:"label"`
	Description *Text     `json:"description,omitempty"`
	NewLabel    *Text     `json:"new_label,omitempty"` // "New …" when "New {label}" does not fit the grammar
	CreatePerm  string    `json:"create_perm"`
	Model       string    `json:"model,omitempty"`        // entries (default): people add entries; items: points to check; dates: proposed dates to answer; survey: points to answer
	ItemAnswers bool      `json:"item_answers,omitempty"` // survey: each point has its own answer options
	Pages       bool      `json:"pages,omitempty"`        // survey with item_answers: a questionnaire, filled page by page
	Settings    []Setting `json:"settings,omitempty"`
}

// Items reports a list type with points (checklists, date finding, polls) instead of entries.
func (d ListTypeDef) Items() bool {
	return d.Model == "items" || d.Model == "dates" || d.Model == "poll" || d.Model == "survey"
}

// Answers reports points answered with answer options (date finding and surveys).
func (d ListTypeDef) Answers() bool { return d.Model == "dates" || d.Model == "survey" }

// Dates reports date finding: the points are proposed dates answered with yes, maybe or no.
func (d ListTypeDef) Dates() bool { return d.Model == "dates" }

type Manifest struct {
	ID          string        `json:"id"`
	Name        Text          `json:"name"`
	Version     string        `json:"version"`
	Kinds       []string      `json:"kinds"`
	Permissions []Permission  `json:"permissions,omitempty"`
	ListTypes   []ListTypeDef `json:"list_types,omitempty"`
}

// EntryCheck is what a list type sees when someone adds an entry.
type EntryCheck struct {
	Settings    map[string]any
	UserEntries int // entries of this person before the new one (also waiting ones)
	AllEntries  int // entries of the list with a place, before the new one
	Columns     int // number of columns of the list
}

// ErrWaitlist from BeforeAdd: the list is full, the entry goes on the waiting list.
var ErrWaitlist = errors.New("waitlist")

// ListType is the behaviour of a list type; the engine does the rest.
type ListType interface {
	// BeforeAdd may refuse a new entry (return an *apperr.Error).
	BeforeAdd(ctx context.Context, tx pgx.Tx, c EntryCheck) error
}

// Plugin is one registered plugin.
type Plugin struct {
	Manifest   Manifest
	Migrations fs.FS // optional: own tables
	Types      map[string]ListType
}

var (
	mu       sync.RWMutex
	plugins  = map[string]*Plugin{}
	perms    = map[string]Permission{}
	types    = map[string]ListTypeDef{}
	impls    = map[string]ListType{}
	compiled *jsonschema.Schema
)

func schema() *jsonschema.Schema {
	if compiled == nil {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
		if err != nil {
			panic(err)
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource("manifest.schema.json", doc); err != nil {
			panic(err)
		}
		compiled = c.MustCompile("manifest.schema.json")
	}
	return compiled
}

// Parse checks a manifest against the schema and the registry rules.
func Parse(raw []byte) (Manifest, error) {
	var m Manifest
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return m, err
	}
	if err := schema().Validate(doc); err != nil {
		return m, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, err
	}
	own := map[string]bool{}
	for _, p := range m.Permissions {
		if !strings.HasPrefix(p.Key, m.ID+".") {
			return m, fmt.Errorf("permission %s must start with %s.", p.Key, m.ID)
		}
		if p.List() && p.Default {
			return m, fmt.Errorf("permission %s: default is only for global permissions", p.Key)
		}
		own[p.Key] = true
	}
	for _, t := range m.ListTypes {
		if !own[t.CreatePerm] || m.perm(t.CreatePerm).List() {
			return m, fmt.Errorf("list type %s: create_perm %s is not declared by the plugin", t.ID, t.CreatePerm)
		}
		keys := map[string]bool{}
		for _, s := range t.Settings {
			if keys[s.Key] {
				return m, fmt.Errorf("list type %s: setting %s declared twice", t.ID, s.Key)
			}
			keys[s.Key] = true
			if err := checkSettingDef(s); err != nil {
				return m, fmt.Errorf("list type %s: %w", t.ID, err)
			}
		}
	}
	return m, nil
}

func (m Manifest) perm(key string) Permission {
	for _, p := range m.Permissions {
		if p.Key == key {
			return p
		}
	}
	return Permission{}
}

func checkSettingDef(s Setting) error {
	switch s.Type {
	case "integer":
		d, ok := s.Default.(float64)
		if !ok || s.Min == nil || s.Max == nil || *s.Min > *s.Max || d < float64(*s.Min) || d > float64(*s.Max) || d != float64(int(d)) {
			return fmt.Errorf("setting %s: integer needs min <= default <= max", s.Key)
		}
	case "boolean":
		if _, ok := s.Default.(bool); !ok {
			return fmt.Errorf("setting %s: default must be a boolean", s.Key)
		}
	case "choice":
		d, ok := s.Default.(string)
		if !ok || !s.hasOption(d) {
			return fmt.Errorf("setting %s: default must be one of the options", s.Key)
		}
	case "text":
		d, ok := s.Default.(string)
		if !ok || s.Max == nil || *s.Max < 1 || utf8.RuneCountInString(d) > *s.Max {
			return fmt.Errorf("setting %s: text needs max and a default string not longer than max", s.Key)
		}
	}
	if s.Type != "choice" && len(s.Options) > 0 {
		return fmt.Errorf("setting %s: options only for choice", s.Key)
	}
	return nil
}

// Register adds a plugin; it panics on an invalid manifest, so a broken
// plugin stops the program at start (and fails the tests), never later.
func Register(raw []byte, migrations fs.FS, impl map[string]ListType) {
	m, err := Parse(raw)
	if err != nil {
		panic(fmt.Sprintf("plugin manifest: %v", err))
	}
	mu.Lock()
	defer mu.Unlock()
	if _, dup := plugins[m.ID]; dup {
		panic("plugin registered twice: " + m.ID)
	}
	for _, p := range m.Permissions {
		perms[p.Key] = p
	}
	for _, t := range m.ListTypes {
		if _, dup := types[t.ID]; dup {
			panic("list type registered twice: " + t.ID)
		}
		if impl[t.ID] == nil {
			panic("list type without implementation: " + t.ID)
		}
		types[t.ID] = t
		impls[t.ID] = impl[t.ID]
	}
	plugins[m.ID] = &Plugin{Manifest: m, Migrations: migrations, Types: impl}
}

// Permission returns a declared permission.
func PermissionDef(key string) (Permission, bool) {
	mu.RLock()
	defer mu.RUnlock()
	p, ok := perms[key]
	return p, ok
}

// Permissions lists all declared permissions, sorted by key.
func Permissions() []Permission {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Permission, 0, len(perms))
	for _, p := range perms {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Type returns a list type with its behaviour.
func Type(id string) (ListTypeDef, ListType, bool) {
	mu.RLock()
	defer mu.RUnlock()
	t, ok := types[id]
	return t, impls[id], ok
}

// Manifests lists all registered plugins, sorted by id.
func All() []*Plugin {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]*Plugin, 0, len(plugins))
	for _, p := range plugins {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Manifest.ID < out[j].Manifest.ID })
	return out
}

// Settings checks list settings against the definitions and fills defaults.
func Settings(def ListTypeDef, in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	known := map[string]bool{}
	for _, s := range def.Settings {
		known[s.Key] = true
		v, ok := in[s.Key]
		if !ok || v == nil {
			out[s.Key] = s.Default
			continue
		}
		switch s.Type {
		case "integer":
			f, ok := v.(float64)
			if !ok || f != float64(int(f)) || f < float64(*s.Min) || f > float64(*s.Max) {
				return nil, fmt.Errorf("%s", s.Key)
			}
			out[s.Key] = f
		case "boolean":
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("%s", s.Key)
			}
			out[s.Key] = b
		case "choice":
			c, ok := v.(string)
			if !ok || !s.hasOption(c) {
				return nil, fmt.Errorf("%s", s.Key)
			}
			out[s.Key] = c
		case "text": // free text, e.g. the thank-you text of a questionnaire
			c, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("%s", s.Key)
			}
			c = strings.TrimSpace(strings.ReplaceAll(c, "\r\n", "\n"))
			if !utf8.ValidString(c) || utf8.RuneCountInString(c) > *s.Max {
				return nil, fmt.Errorf("%s", s.Key)
			}
			out[s.Key] = c
		}
	}
	for k := range in {
		if !known[k] {
			return nil, fmt.Errorf("%s", k)
		}
	}
	return out, nil
}
